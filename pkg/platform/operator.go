/*
Licensed to the Apache Software Foundation (ASF) under one or more
contributor license agreements.  See the NOTICE file distributed with
this work for additional information regarding copyright ownership.
The ASF licenses this file to You under the Apache License, Version 2.0
(the "License"); you may not use this file except in compliance with
the License.  You may obtain a copy of the License at

   http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package platform

import (
	"context"
	"os"
	"strings"

	camelv1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
	"github.com/apache/camel-k/v2/pkg/util/defaults"
	"github.com/apache/camel-k/v2/pkg/util/kubernetes"
	coordination "k8s.io/api/coordination/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/apache/camel-k/v2/pkg/util/log"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	OperatorWatchNamespaceEnvVariable                = "WATCH_NAMESPACE"
	operatorNamespaceEnvVariable                     = "NAMESPACE"
	OperatorBuildStrategyEnvVar                      = "BUILD_STRATEGY"
	OperatorIntegrationMaxConcurrentReconcilesEnvVar = "INTEGRATION_MAX_CONCURRENT_RECONCILES"
	OperatorPipeMaxConcurrentReconcilesEnvVar        = "PIPE_MAX_CONCURRENT_RECONCILES"
	OperatorClientQPSEnvVar                          = "CLIENT_QPS"
	OperatorClientBurstEnvVar                        = "CLIENT_BURST"
	OperatorMetricsCertDirEnvVar                     = "METRICS_CERT_DIR"

	defaultIntegrationMaxConcurrentReconciles = 1
	defaultPipeMaxConcurrentReconciles        = 1
	defaultClientQPS                          = float32(20)
	defaultClientBurst                        = 200
)

const OperatorLockName = "camel-k-lock"

var OperatorImage string

// CertManagerInstalled is computed once at operator bootstrap and reports whether
// cert-manager's ClusterIssuer CRD is available on the cluster.
var CertManagerInstalled bool

// IsCurrentOperatorGlobal returns true if the operator is configured to watch all namespaces.
func IsCurrentOperatorGlobal() bool {
	if watchNamespace, envSet := os.LookupEnv(OperatorWatchNamespaceEnvVariable); !envSet || strings.TrimSpace(watchNamespace) == "" {
		log.Debug("Operator is global to all namespaces")

		return true
	}

	log.Debug("Operator is local to namespace")

	return false
}

// GetOperatorWatchNamespace returns the namespace the operator watches.
func GetOperatorWatchNamespace() string {
	if namespace, envSet := os.LookupEnv(OperatorWatchNamespaceEnvVariable); envSet {
		return namespace
	}

	return ""
}

// GetOperatorNamespace returns the namespace where the current operator is located (if set).
func GetOperatorNamespace() string {
	if podNamespace, envSet := os.LookupEnv(operatorNamespaceEnvVariable); envSet {
		return podNamespace
	}

	return ""
}

// GetOperatorLockName returns the name of the lock lease that is electing a leader on the particular namespace.
func GetOperatorLockName(operatorID string) string {
	return operatorID + "-lock"
}

// IsNamespaceLocked tells if the namespace contains a lock indicating that an operator owns it.
// Note: coordinationv1.Lease is excluded from the controller-runtime client cache in pkg/cmd/operator/operator.go
// (via Client.Cache.DisableFor) and granted read-only get via operator-cluster-role-leases specifically for this check.
// When IsNamespaceLocked is removed in v3, make sure to also remove that cache exclusion and ClusterRole/ClusterRoleBinding.
func IsNamespaceLocked(ctx context.Context, c ctrl.Reader, namespace string) (bool, error) {
	if namespace == "" {
		return false, nil
	}

	lease := coordination.Lease{}
	if err := c.Get(ctx, ctrl.ObjectKey{Namespace: namespace, Name: OperatorLockName}, &lease); err == nil || !k8serrors.IsNotFound(err) {
		return true, err
	}

	return false, nil
}

// IsOperatorAllowedOnNamespace returns true if the current operator is allowed to react on changes in the given namespace.
func IsOperatorAllowedOnNamespace(ctx context.Context, c ctrl.Reader, namespace string) (bool, error) {
	// allow all local operators
	if !IsCurrentOperatorGlobal() {
		return true, nil
	}

	// allow global operators that use a proper operator id
	if defaults.OperatorID() != "" {
		log.Debugf("Operator ID: %s", defaults.OperatorID())

		return true, nil
	}

	operatorNamespace := GetOperatorNamespace()
	if operatorNamespace == namespace {
		// Global operator is allowed on its own namespace
		return true, nil
	}
	alreadyOwned, err := IsNamespaceLocked(ctx, c, namespace)
	if err != nil {
		log.Debugf("Error occurred while testing whether namespace is locked: %v", err)

		return false, err
	}

	log.Debugf("Lock status of namespace %s: %t", namespace, alreadyOwned)

	return !alreadyOwned, nil
}

// IsOperatorHandler checks on resource operator id annotation and this operator instance id.
// Operators matching the annotation operator id are allowed to reconcile.
// For legacy resources that are missing a proper operator id annotation the default global operator or the local
// operator in this namespace are candidates for reconciliation.
func IsOperatorHandler(object ctrl.Object) bool {
	if object == nil {
		return true
	}
	resourceID := camelv1.GetOperatorIDAnnotation(object)
	operatorID := defaults.OperatorID()

	// allow operator with matching id to handle the resource
	if resourceID == operatorID {
		return true
	}

	return resourceID == ""
}

// IsOperatorHandlerConsideringLock uses normal IsOperatorHandler checks and adds additional check for legacy resources
// that are missing a proper operator id annotation. In general two kind of operators race for reconcile these legacy resources.
// The local operator for this namespace and the default global operator instance. Based on the existence of a namespace
// lock the current local operator has precedence. When no lock exists the default global operator should reconcile.
func IsOperatorHandlerConsideringLock(ctx context.Context, c ctrl.Reader, namespace string, object ctrl.Object) bool {
	isHandler := IsOperatorHandler(object)
	if !isHandler {
		return false
	}

	resourceID := camelv1.GetOperatorIDAnnotation(object)
	// add additional check on resources missing an operator id
	if resourceID == "" {
		operatorNamespace := GetOperatorNamespace()
		if operatorNamespace == namespace {
			// Global operator is allowed on its own namespace
			return true
		}

		if locked, err := IsNamespaceLocked(ctx, c, namespace); err != nil || locked {
			// namespace is locked so local operators do have precedence
			return !IsCurrentOperatorGlobal()
		}
	}

	return true
}

// FilteringFuncs do preliminary checks to determine if certain events should be handled by the controller
// based on labels on the resources (e.g. camel.apache.org/operator.id) and the operator configuration,
// before handing the computation over to the user code.
type FilteringFuncs[T ctrl.Object] struct {
	// Create returns true if the Create event should be processed
	CreateFunc func(event.TypedCreateEvent[T]) bool

	// Delete returns true if the Delete event should be processed
	DeleteFunc func(event.TypedDeleteEvent[T]) bool

	// Update returns true if the Update event should be processed
	UpdateFunc func(event.TypedUpdateEvent[T]) bool

	// Generic returns true if the Generic event should be processed
	GenericFunc func(event.TypedGenericEvent[T]) bool
}

func (f FilteringFuncs[T]) Create(e event.TypedCreateEvent[T]) bool {
	if !IsOperatorHandler(e.Object) {
		return false
	}
	if f.CreateFunc != nil {
		return f.CreateFunc(e)
	}

	return true
}

func (f FilteringFuncs[T]) Delete(e event.TypedDeleteEvent[T]) bool {
	if !IsOperatorHandler(e.Object) {
		return false
	}
	if f.DeleteFunc != nil {
		return f.DeleteFunc(e)
	}

	return true
}

func (f FilteringFuncs[T]) Update(e event.TypedUpdateEvent[T]) bool {
	if !IsOperatorHandler(e.ObjectNew) {
		return false
	}
	if camelv1.GetOperatorIDAnnotation(e.ObjectOld) != camelv1.GetOperatorIDAnnotation(e.ObjectNew) {
		// Always force reconciliation when the object becomes managed by the current operator
		return true
	}
	if kubernetes.GetIntegrationProfileResource(e.ObjectOld) != kubernetes.GetIntegrationProfileResource(e.ObjectNew) {
		// Always force reconciliation when the object gets attached to a new integration profile
		return true
	}
	if f.UpdateFunc != nil {
		return f.UpdateFunc(e)
	}

	return true
}

func (f FilteringFuncs[T]) Generic(e event.TypedGenericEvent[T]) bool {
	if !IsOperatorHandler(e.Object) {
		return false
	}
	if f.GenericFunc != nil {
		return f.GenericFunc(e)
	}

	return true
}

// GetIntegrationMaxConcurrentReconciles returns the configured max concurrent reconciles for the integration controller.
func GetIntegrationMaxConcurrentReconciles() int {
	return GetEnvOrDefaultAsInt(OperatorIntegrationMaxConcurrentReconcilesEnvVar, defaultIntegrationMaxConcurrentReconciles)
}

// GetPipeMaxConcurrentReconciles returns the configured max concurrent reconciles for the pipe controller.
func GetPipeMaxConcurrentReconciles() int {
	return GetEnvOrDefaultAsInt(OperatorPipeMaxConcurrentReconcilesEnvVar, defaultPipeMaxConcurrentReconciles)
}

// GetClientQPS returns the configured QPS for the operator client.
func GetClientQPS() float32 {
	return GetEnvOrDefaultAsFloat32(OperatorClientQPSEnvVar, defaultClientQPS)
}

// GetClientBurst returns the configured Burst for the operator client.
func GetClientBurst() int {
	return GetEnvOrDefaultAsInt(OperatorClientBurstEnvVar, defaultClientBurst)
}

// GetMetricsCertDir returns the configured certificate directory for the operator metrics endpoint.
func GetMetricsCertDir() string {
	return strings.TrimSpace(GetEnvOrDefault(OperatorMetricsCertDirEnvVar, ""))
}

var _ predicate.Predicate = FilteringFuncs[ctrl.Object]{}
