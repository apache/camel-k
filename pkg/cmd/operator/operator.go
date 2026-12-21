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

package operator

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"k8s.io/klog/v2"

	"go.uber.org/automaxprocs/maxprocs"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/types"
	toolscache "k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	zapctrl "sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/manager/signals"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/apache/camel-k/v2/pkg/apis"
	v1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
	servingv1 "github.com/apache/camel-k/v2/pkg/apis/duck/knative/serving/v1"
	"github.com/apache/camel-k/v2/pkg/client"
	"github.com/apache/camel-k/v2/pkg/controller"
	"github.com/apache/camel-k/v2/pkg/install"
	"github.com/apache/camel-k/v2/pkg/platform"
	"github.com/apache/camel-k/v2/pkg/util"
	"github.com/apache/camel-k/v2/pkg/util/defaults"
	"github.com/apache/camel-k/v2/pkg/util/kubernetes"
	logutil "github.com/apache/camel-k/v2/pkg/util/log"
)

const (
	devRegistryselfSignedKey = "/tmp/registry.key"
	devRegistryselfSignedCrt = "/tmp/registry.crt"
)

var log = logutil.Log.WithName("cmd")

func printVersion() {
	log.Info("Go Version: " + runtime.Version())
	log.Info(fmt.Sprintf("Go OS/Arch: %s/%s", runtime.GOOS, runtime.GOARCH))
	log.Info(fmt.Sprintf("Camel K Operator Version: %v", defaults.Version))
	log.Info(fmt.Sprintf("Camel K Default Runtime Version: %v", defaults.DefaultRuntimeVersion))
	log.Info(fmt.Sprintf("Camel K Default Runtime Provider: %v", defaults.DefaultRuntimeProvider))
	log.Info(fmt.Sprintf("Camel K Git Commit: %v", defaults.GitCommit))
	log.Info(fmt.Sprintf("Camel K Operator ID: %v", defaults.OperatorID()))

	// Will only appear if DEBUG level has been enabled using the env var LOG_LEVEL
	log.Debug("*** DEBUG level messages will be logged ***")
}

// Run starts the Camel K operator.
func Run(healthPort, monitoringPort int32, leaderElection bool, leaderElectionID string) {
	flag.Parse()

	// The logger instantiated here can be changed to any logger
	// implementing the logr.Logger interface. This logger will
	// be propagated through the whole operator, generating
	// uniform and structured logs.

	// The constants specified here are zap specific
	var logLevel zapcore.Level
	logLevelVal, ok := os.LookupEnv("LOG_LEVEL")
	if ok {
		switch strings.ToLower(logLevelVal) {
		case "error":
			logLevel = zapcore.ErrorLevel
		case "info":
			logLevel = zapcore.InfoLevel
		case "debug":
			logLevel = zapcore.DebugLevel
		default:
			customLevel, err := strconv.Atoi(strings.ToLower(logLevelVal))
			exitOnError(err, "Invalid log-level")
			int8Lev, err := util.IToInt8(customLevel)
			exitOnError(err, "Invalid log-level")
			// Need to multiply by -1 to turn logr expected level into zap level
			logLevel = zapcore.Level(*int8Lev * -1)
		}
	} else {
		logLevel = zapcore.InfoLevel
	}

	// Use and set atomic level that all following log events are compared with
	// in order to evaluate if a given log level on the event is enabled.
	logf.SetLogger(zapctrl.New(func(o *zapctrl.Options) {
		o.Development = false
		o.Level = zap.NewAtomicLevelAt(logLevel)
	}))

	klog.SetLogger(log.AsLogger())

	_, err := maxprocs.Set(maxprocs.Logger(func(f string, a ...any) { log.Info(fmt.Sprintf(f, a)) }))
	if err != nil {
		log.Error(err, "failed to set GOMAXPROCS from cgroups")
	}

	printVersion()

	watchNamespace, err := getWatchNamespace()
	exitOnError(err, "failed to get watch namespace")

	ctx := signals.SetupSignalHandler()

	cfg, err := config.GetConfig()
	exitOnError(err, "cannot get client config")
	// Increase maximum burst and QPS used by client-side throttling,
	// to prevent API requests from being throttled during startup or high reconciliation loads.
	cfg.QPS = platform.GetClientQPS()
	cfg.Burst = platform.GetClientBurst()
	bootstrapClient, err := client.NewClientWithConfig(false, cfg)
	exitOnError(err, "cannot initialize client")

	operatorNamespace := platform.GetOperatorNamespace()
	if operatorNamespace == "" {
		// Fallback to using the watch namespace when the operator is not in-cluster.
		// It does not support local (off-cluster) operator watching resources globally,
		// in which case it's not possible to determine a namespace.
		operatorNamespace = watchNamespace
		if operatorNamespace == "" {
			leaderElection = false
			log.Info("unable to determine namespace for leader election")
		}
	}

	// Set the operator container image if it runs in-container
	platform.OperatorImage, err = getOperatorImage(ctx, bootstrapClient)
	if err != nil {
		log.Info("WARN: Camel K operator is running outside a container. Some features (eg, running build in pod mode) may be disabled!")
	}

	if !leaderElection {
		log.Info("Leader election is disabled!")
	}

	hasIntegrationLabel, err := labels.NewRequirement(v1.IntegrationLabel, selection.Exists, []string{})
	exitOnError(err, "cannot create Integration label selector")
	labelsSelector := labels.NewSelector().Add(*hasIntegrationLabel)

	selector := cache.ByObject{
		Label: labelsSelector,
	}

	cacheConfigs := getNamespacesSelector(operatorNamespace, watchNamespace)
	if !platform.IsCurrentOperatorGlobal() {
		log.Infof("This operator is configured to watch only %s namespace(s)", watchNamespace)
		selector = cache.ByObject{
			Label:      labelsSelector,
			Namespaces: cacheConfigs,
		}
	} else {
		log.Info("This operator is global and will watch all namespaces!")
	}

	selectors := map[ctrl.Object]cache.ByObject{
		&corev1.Pod{}:        selector,
		&appsv1.Deployment{}: selector,
		&batchv1.Job{}:       selector,
	}

	if ok, err := kubernetes.IsAPIResourceInstalled(bootstrapClient, servingv1.SchemeGroupVersion.String(),
		reflect.TypeFor[servingv1.Service]().Name()); ok && err == nil {
		selectors[&servingv1.Service{}] = selector
	}

	if ok, err := kubernetes.IsAPIResourceInstalled(bootstrapClient, batchv1.SchemeGroupVersion.String(),
		reflect.TypeFor[batchv1.CronJob]().Name()); ok && err == nil {
		selectors[&batchv1.CronJob{}] = selector
	}

	if platform.CertManagerInstalled, err = kubernetes.IsAPIResourceInstalled(bootstrapClient, "cert-manager.io/v1", "ClusterIssuer"); err != nil {
		log.Error(err, "failed to check for cert-manager presence, assuming not installed")
	}

	options := cache.Options{
		ByObject:                 selectors,
		DefaultWatchErrorHandler: newWatchErrorHandler(),
	}

	if !platform.IsCurrentOperatorGlobal() {
		options.DefaultNamespaces = cacheConfigs
	}

	mgr, err := manager.New(cfg, manager.Options{
		LeaderElection:                leaderElection,
		LeaderElectionNamespace:       operatorNamespace,
		LeaderElectionID:              leaderElectionID,
		LeaderElectionResourceLock:    resourcelock.LeasesResourceLock,
		LeaderElectionReleaseOnCancel: true,
		HealthProbeBindAddress:        ":" + strconv.Itoa(int(healthPort)),
		Metrics:                       newMetricsServerOptions(monitoringPort, platform.GetMetricsCertDir()),
		Cache:                         options,
		Client: ctrl.Options{
			Cache: &ctrl.CacheOptions{
				// Avoid caching Leases across the cluster (e.g., kube-node-lease) so
				// IsNamespaceLocked performs a direct GET instead of requiring cluster-wide list/watch.
				DisableFor: []ctrl.Object{
					&coordinationv1.Lease{},
				},
			},
		},
	})
	exitOnError(err, "")

	log.Info("Configuring manager")
	// Initialize environment platform configuration
	platform.InitPlatform()
	exitOnError(mgr.AddHealthzCheck("health-probe", healthz.Ping), "Unable add liveness check")
	exitOnError(apis.AddToScheme(mgr.GetScheme()), "")
	ctrlClient, err := client.FromManager(mgr)
	exitOnError(err, "")
	exitOnError(controller.AddToManager(ctx, mgr, ctrlClient), "")

	log.Info("Installing operator resources")
	installCtx, installCancel := context.WithTimeout(ctx, 1*time.Minute)
	defer installCancel()
	install.OperatorStartupOptionalTools(installCtx, bootstrapClient, log)

	devRegistryEnvVal, devReg := os.LookupEnv("ENABLE_DEV_REGISTRY")
	if devReg && devRegistryEnvVal == "true" {
		setupDevContainerRegistry(ctx, bootstrapClient, operatorNamespace)
	}

	log.Info("Starting the manager")
	exitOnError(mgr.Start(ctx), "manager exited non-zero")
}

func newMetricsServerOptions(monitoringPort int32, certDir string) metricsserver.Options {
	return metricsserver.Options{
		BindAddress:   ":" + strconv.Itoa(int(monitoringPort)),
		SecureServing: certDir != "",
		CertDir:       certDir,
	}
}

func isMissingResourceWatchError(err error) bool {
	return k8serrors.IsNotFound(err) || meta.IsNoMatchError(err)
}

func newWatchErrorHandler() toolscache.WatchErrorHandlerWithContext {
	return newWatchErrorHandlerWithFallback(toolscache.DefaultWatchErrorHandler)
}

func newWatchErrorHandlerWithFallback(fallback toolscache.WatchErrorHandlerWithContext) toolscache.WatchErrorHandlerWithContext {
	var seen sync.Map

	return func(ctx context.Context, r *toolscache.Reflector, err error) {
		if isMissingResourceWatchError(err) {
			typeDesc := ""
			reflectorName := ""
			if r != nil {
				typeDesc = r.TypeDescription()
				reflectorName = r.Name()
			}
			key := reflectorName + ":" + typeDesc
			if _, loaded := seen.LoadOrStore(key, struct{}{}); !loaded {
				log.Infof("Resource type %q is not available on the cluster; the watch keeps retrying with backoff (%v)", typeDesc, err)
			} else {
				log.Debugf("Resource type %q is still not available on the cluster (%v)", typeDesc, err)
			}

			return
		}

		if fallback != nil {
			fallback(ctx, r, err)
		}
	}
}

func getNamespacesSelector(operatorNamespace string, watchNamespace string) map[string]cache.Config {
	namespacesSelector := map[string]cache.Config{
		// The same operator namespace is needed while the operator stores
		// Builds and IntegrationKits and CamelCatalogs in its namespace
		// TODO: remove this when we either remove those CR or we move them in the tenant namespace only
		operatorNamespace: {},
	}

	for ns := range strings.SplitSeq(watchNamespace, ",") {
		ns = strings.TrimSpace(ns)
		if ns == "" || ns == operatorNamespace {
			continue
		}

		namespacesSelector[ns] = cache.Config{}
	}

	return namespacesSelector
}

// getWatchNamespace returns the Namespace the operator should be watching for changes.
func getWatchNamespace() (string, error) {
	ns, found := os.LookupEnv(platform.OperatorWatchNamespaceEnvVariable)
	if !found {
		return "", fmt.Errorf("%s must be set", platform.OperatorWatchNamespaceEnvVariable)
	}

	return ns, nil
}

// getOperatorImage returns the image currently used by the running operator if present (when running out of cluster, it may be absent).
func getOperatorImage(ctx context.Context, kubeClient client.Client) (string, error) {
	podName := os.Getenv("POD_NAME")
	podNamespace := os.Getenv("NAMESPACE")

	if podName == "" {
		return "", errors.New("POD_NAME environment variable is not set")
	}
	if podNamespace == "" {
		return "", errors.New("NAMESPACE environment variable is not set")
	}

	pod := &corev1.Pod{}
	if err := kubeClient.Get(ctx, types.NamespacedName{
		Name:      podName,
		Namespace: podNamespace,
	}, pod); err != nil {
		return "", fmt.Errorf("failed to get operator pod %s/%s: %w",
			podNamespace, podName, err)
	}

	for _, container := range pod.Spec.Containers {
		if container.Name == "camel-k-operator" {
			return container.Image, nil
		}
	}

	return "", fmt.Errorf(
		"camel-k-operator container not found in pod %s/%s",
		podNamespace,
		podName,
	)
}

// setupDevContainerRegistry is in charge to setup the development container registry configuration.
func setupDevContainerRegistry(ctx context.Context, bootstrapClient client.Client, operatorNamespace string) {
	// Only enable registry protected by secret if configured
	devRegistrySecretEnvVal, devRegSecret := os.LookupEnv("ENABLE_DEV_REGISTRY_SECRET")
	withSecret := devRegSecret && devRegistrySecretEnvVal == "true"
	log.Info("Installing development container registry")
	if withSecret {
		log.Info("NOTE: ENABLE_DEV_REGISTRY_SECRET is set, mind to provide a secret with the expected default values (see docs) " +
			" in the Integration namespace and to pull images with it.")
	}
	log.Info("WARNING: the internal development container registry is ephemeral and not secured. " +
		"It MUST be considered for DEVELOPMENT and DEMO purposes only. Make sure to read documentation and switch to " +
		"a production grade container registry when moving the operator to a production environment.")
	registryCtx, registryCancel := context.WithTimeout(ctx, 1*time.Minute)
	defer registryCancel()
	if err := install.CreateContainerRegistrySelfSignedCerts(ctx, devRegistryselfSignedKey, devRegistryselfSignedCrt); err != nil {
		log.Error(err, "could not generate development container registry self signed certificate")

		return
	}
	crtSecret, err := kubernetes.TLSSecretFromFiles(ctx, operatorNamespace, "registry-tls", devRegistryselfSignedKey, devRegistryselfSignedCrt)
	if err != nil {
		log.Error(err, "could not generate development container registry self signed certificate secret")

		return
	}
	overrideConf, err := install.OperatorStartupRegistry(registryCtx, bootstrapClient, withSecret, crtSecret)
	if err != nil {
		log.Error(err, "could not install the development container registry")

		return
	}

	install.OverrideRegistryConfiguration(overrideConf)
}

func exitOnError(err error, msg string) {
	if err != nil {
		log.Error(err, msg)
		os.Exit(1)
	}
}
