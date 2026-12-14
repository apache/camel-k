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

package trait

import (
	"errors"
	"fmt"
	"slices"

	traitv1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1/trait"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	deployerTraitID    = "deployer"
	deployerTraitOrder = 900
)

type deployerTrait struct {
	BasePlatformTrait
	traitv1.DeployerTrait `property:",squash"`
}

var _ ControllerStrategySelector = &deployerTrait{}

func newDeployerTrait() Trait {
	return &deployerTrait{
		BasePlatformTrait: NewBasePlatformTrait(deployerTraitID, deployerTraitOrder),
	}
}

func (t *deployerTrait) Configure(e *Environment) (bool, *TraitCondition, error) {
	var condition *TraitCondition

	return e.Integration != nil, condition, nil
}

func (t *deployerTrait) Apply(e *Environment) error {
	e.PostActions = append(e.PostActions, func(env *Environment) error {
		applier := e.Client.ServerOrClientSideApplier()
		snapshots := make([]resourceSnapshot, 0, env.Resources.Size())

		for _, resource := range env.Resources.Items() {
			previous, err := deepCopyResource(resource)
			if err != nil {
				operationErr := fmt.Errorf(
					"unable to snapshot resource %s/%s: %w",
					resource.GetNamespace(), resource.GetName(), err,
				)
				rollbackErr := rollbackResources(e, snapshots)

				return fatalDeploymentError(operationErr, rollbackErr)
			}

			err = e.Client.Get(e.Ctx, ctrl.ObjectKeyFromObject(resource), previous)

			switch {
			case k8serrors.IsNotFound(err):
				previous = nil
			case err != nil:
				operationErr := fmt.Errorf(
					"unable to snapshot resource %s/%s: %w",
					resource.GetNamespace(), resource.GetName(), err,
				)
				rollbackErr := rollbackResources(e, snapshots)

				return fatalDeploymentError(operationErr, rollbackErr)
			}

			// Save the original state before applying because an apply can fail
			// after the API server has already persisted the requested changes.
			snapshots = append(snapshots, resourceSnapshot{
				resource: resource,
				previous: previous,
			})

			if err := applier.Apply(e.Ctx, resource); err != nil {
				operationErr := fmt.Errorf(
					"unable to apply resource %s/%s: %w",
					resource.GetNamespace(), resource.GetName(), err,
				)
				rollbackErr := rollbackResources(e, snapshots)

				return fatalDeploymentError(operationErr, rollbackErr)
			}
		}

		return nil
	})

	return nil
}

// resourceSnapshot records a generated resource and its state immediately
// before its apply attempt. It is appended before Apply so rollback also covers
// an apply that returns an error after persisting changes. A nil previous value
// means the resource did not exist before the attempt and should be deleted.
type resourceSnapshot struct {
	resource ctrl.Object
	previous ctrl.Object
}

func deepCopyResource(resource ctrl.Object) (ctrl.Object, error) {
	resourceCopy, ok := resource.DeepCopyObject().(ctrl.Object)
	if !ok {
		return nil, fmt.Errorf("cannot copy %T as a Kubernetes client object", resource)
	}

	return resourceCopy, nil
}

// rollbackResources restores the resources touched by a failed deployment.
// It works in reverse order and makes a best-effort attempt for every resource.
func rollbackResources(e *Environment, snapshots []resourceSnapshot) error {
	var rollbackErrors []error

	for _, snapshot := range slices.Backward(snapshots) {
		current, err := deepCopyResource(snapshot.resource)
		if err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf(
				"unable to copy resource %s/%s during rollback: %w",
				snapshot.resource.GetNamespace(), snapshot.resource.GetName(), err,
			))
		} else if err := e.Client.Delete(e.Ctx, current); err != nil && !k8serrors.IsNotFound(err) {
			rollbackErrors = append(rollbackErrors, fmt.Errorf(
				"unable to delete resource %s/%s during rollback: %w",
				snapshot.resource.GetNamespace(), snapshot.resource.GetName(), err,
			))
		}

		if snapshot.previous != nil {
			previous, err := deepCopyResource(snapshot.previous)
			if err != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf(
					"unable to copy previous resource %s/%s during rollback: %w",
					snapshot.previous.GetNamespace(), snapshot.previous.GetName(), err,
				))
			} else {
				previous.SetResourceVersion("")
				previous.SetUID("")
				previous.SetGeneration(0)
				previous.SetCreationTimestamp(metav1.Time{})
				previous.SetDeletionTimestamp(nil)
				previous.SetDeletionGracePeriodSeconds(nil)
				previous.SetManagedFields(nil)

				if err := e.Client.Create(e.Ctx, previous); err != nil {
					rollbackErrors = append(rollbackErrors, fmt.Errorf(
						"unable to recreate previous resource %s/%s during rollback: %w",
						previous.GetNamespace(), previous.GetName(), err,
					))
				}
			}
		}
	}

	return errors.Join(rollbackErrors...)
}

func fatalDeploymentError(operationErr, rollbackErr error) error {
	if rollbackErr != nil {
		return newFatalPostActionError(fmt.Errorf(
			"integration upgrade did not go through; rollback was incomplete: %w",
			errors.Join(operationErr, rollbackErr),
		))
	}

	return newFatalPostActionError(fmt.Errorf(
		"integration upgrade did not go through; previous generation has been preserved: %w",
		operationErr,
	))
}

func (t *deployerTrait) SelectControllerStrategy(e *Environment) (*ControllerStrategy, error) {
	//nolint:staticcheck
	if t.Kind != "" {
		strategy := ControllerStrategy(t.Kind)

		return &strategy, nil
	}

	return nil, nil //nolint:nilnil
}

func (t *deployerTrait) ControllerStrategySelectorOrder() int {
	return 0
}

// RequiresIntegrationPlatform overrides base class method.
func (t *deployerTrait) RequiresIntegrationPlatform() bool {
	return false
}
