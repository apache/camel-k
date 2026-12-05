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
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	v1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
	traitv1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1/trait"
	serving "github.com/apache/camel-k/v2/pkg/apis/duck/knative/serving/v1"
	"github.com/apache/camel-k/v2/pkg/util/boolean"
	"github.com/apache/camel-k/v2/pkg/util/camel"
	"github.com/apache/camel-k/v2/pkg/util/kubernetes"
	"github.com/apache/camel-k/v2/pkg/util/log"
	"github.com/apache/camel-k/v2/pkg/util/property"
	utilResource "github.com/apache/camel-k/v2/pkg/util/resource"
)

const (
	mountTraitID    = "mount"
	mountTraitOrder = 1620
)

type mountTrait struct {
	BasePlatformTrait
	traitv1.MountTrait `property:",squash"`
}

func newMountTrait() Trait {
	return &mountTrait{
		// Must follow immediately the container and init-containers trait
		BasePlatformTrait: NewBasePlatformTrait(mountTraitID, mountTraitOrder),
	}
}

func (t *mountTrait) Configure(e *Environment) (bool, *TraitCondition, error) {
	if e.Integration == nil || !e.IntegrationInRunningPhases() {
		return false, nil, nil
	}
	// Validate resources and pvcs
	for _, c := range t.Configs {
		if !strings.HasPrefix(c, "configmap:") && !strings.HasPrefix(c, "secret:") {
			return false, nil, fmt.Errorf("unsupported config %s, must be a configmap or secret resource", c)
		}
	}
	for _, r := range t.Resources {
		if !strings.HasPrefix(r, "configmap:") && !strings.HasPrefix(r, "secret:") {
			return false, nil, fmt.Errorf("unsupported resource %s, must be a configmap or secret resource", r)
		}
	}

	return true, nil, nil
}

func (t *mountTrait) Apply(e *Environment) error {
	container := e.GetIntegrationContainer()
	if container == nil {
		return fmt.Errorf("unable to find integration container: %s", e.Integration.Name)
	}

	var volumes *[]corev1.Volume
	var initContainers *[]corev1.Container
	visited := false

	// Deployment
	if err := e.Resources.VisitDeploymentE(func(deployment *appsv1.Deployment) error {
		volumes = &deployment.Spec.Template.Spec.Volumes
		initContainers = &deployment.Spec.Template.Spec.InitContainers
		visited = true

		return nil
	}); err != nil {
		return err
	}

	// Knative Service
	if err := e.Resources.VisitKnativeServiceE(func(service *serving.Service) error {
		volumes = &service.Spec.Template.Spec.Volumes
		initContainers = &service.Spec.Template.Spec.InitContainers
		visited = true

		return nil
	}); err != nil {
		return err
	}

	// CronJob
	if err := e.Resources.VisitCronJobE(func(cron *batchv1.CronJob) error {
		volumes = &cron.Spec.JobTemplate.Spec.Template.Spec.Volumes
		initContainers = &cron.Spec.JobTemplate.Spec.Template.Spec.InitContainers
		visited = true

		return nil
	}); err != nil {
		return err
	}

	if visited {
		// Volumes declared in the trait config/resource options
		// as this func influences the application.properties
		// must be set as the first one to execute
		err := t.configureVolumesAndMounts(e, volumes, &container.VolumeMounts, initContainers)
		if err != nil {
			return err
		}
		// Here we configure the application.properties
		t.addSourcesProperties(e)
		if props, err := t.computeApplicationProperties(e); err != nil {
			return err
		} else if props != nil {
			e.Resources.Add(props)
		}
		// Volumes declared in the Integration resources (including the application.properties Configmap)
		t.configureCamelVolumesAndMounts(e, volumes, &container.VolumeMounts)
	}

	return nil
}

// configureVolumesAndMounts is in charge to mount volumes and mounts coming from the trait configuration.
// icnts holds the InitContainers which also require to be mounted with the shared volumes.
//
//nolint:gocognit
func (t *mountTrait) configureVolumesAndMounts(
	e *Environment,
	vols *[]corev1.Volume,
	mnts *[]corev1.VolumeMount,
	icnts *[]corev1.Container,
) error {
	for _, c := range t.Configs {
		if conf, parseErr := utilResource.ParseConfig(c); parseErr == nil {
			// Let Camel parse these resources as properties
			destFilePath := t.mountResource(vols, mnts, icnts, conf)
			e.appendCloudPropertiesLocation(destFilePath)
		} else {
			return parseErr
		}
	}
	resources := make([]*utilResource.Config, 0, len(t.Resources))
	for _, r := range t.Resources {
		res, parseErr := utilResource.ParseResource(r)
		if parseErr != nil {
			return parseErr
		}
		resources = append(resources, res)
	}
	if err := t.mountResources(e, vols, mnts, icnts, resources); err != nil {
		return err
	}
	for _, v := range t.Volumes {
		volume, volumeMount, parseErr := ParseAndCreateVolume(e, v)
		if parseErr != nil {
			return parseErr
		}
		*vols = append(*vols, *volume)
		*mnts = append(*mnts, *volumeMount)
		for i := range *icnts {
			(*icnts)[i].VolumeMounts = append((*icnts)[i].VolumeMounts, *volumeMount)
		}
	}
	for _, v := range t.EmptyDirs {
		volume, volumeMount, parseErr := ParseEmptyDirVolume(v)
		if parseErr != nil {
			return parseErr
		}
		*vols = append(*vols, *volume)
		*mnts = append(*mnts, *volumeMount)
		for i := range *icnts {
			(*icnts)[i].VolumeMounts = append((*icnts)[i].VolumeMounts, *volumeMount)
		}
	}
	// Mount the agent volume if any agent exists
	trait := e.Catalog.GetTrait(jvmTraitID)
	if trait != nil {
		jvm, ok := trait.(*jvmTrait)
		if ok && jvm.hasJavaAgents() {
			volume, volumeMount, parseErr := ParseEmptyDirVolume(fmt.Sprintf("%s:%s", defaultAgentVolume, defaultAgentDir))
			if parseErr != nil {
				return parseErr
			}
			*vols = append(*vols, *volume)
			*mnts = append(*mnts, *volumeMount)
			for i := range *icnts {
				(*icnts)[i].VolumeMounts = append((*icnts)[i].VolumeMounts, *volumeMount)
			}
		}

		// Mount CA cert truststore volume if configured
		if ok && jvm.hasCACerts() {
			mountPath := jvm.getCACertMountPath()

			// EmptyDir volume for truststore output
			trustStoreVolume := corev1.Volume{
				Name:     caCertVolumeName,
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			}
			*vols = append(*vols, trustStoreVolume)

			// Mount truststore to main container
			*mnts = append(*mnts, corev1.VolumeMount{
				Name:      caCertVolumeName,
				MountPath: mountPath,
				ReadOnly:  true,
			})

			// Mount truststore volume to init containers
			for i := range *icnts {
				(*icnts)[i].VolumeMounts = append((*icnts)[i].VolumeMounts,
					corev1.VolumeMount{
						Name:      caCertVolumeName,
						MountPath: mountPath,
					},
				)
			}
		}
	}

	return nil
}

// configureCamelVolumesAndMounts is in charge to mount volumes and mounts coming from Camel configuration
// (ie, sources, properties, kamelets, etcetera).
func (t *mountTrait) configureCamelVolumesAndMounts(e *Environment, vols *[]corev1.Volume, mnts *[]corev1.VolumeMount) {
	// Sources index
	idx := 0
	// Configmap index (may differ as generated sources can have a different name)
	cmx := 0
	for _, s := range e.Integration.AllSources() {
		// We don't process routes embedded (native) or Kamelets
		if e.isEmbedded(s) || s.IsGeneratedFromKamelet() {
			continue
		}
		// Routes are copied under /etc/camel/sources and discovered by the runtime accordingly
		cmName := fmt.Sprintf("%s-source-%03d", e.Integration.Name, cmx)
		if s.ContentRef != "" {
			cmName = s.ContentRef
		}
		cmKey := "content"
		if s.ContentKey != "" {
			cmKey = s.ContentKey
		}
		resName := strings.TrimPrefix(s.Name, "/")
		refName := fmt.Sprintf("i-source-%03d", idx)
		resPath := filepath.Join(camel.SourcesMountPath, resName)
		vol := getVolume(refName, "configmap", cmName, cmKey, resName)
		mnt := getMount(refName, resPath, resName, true)

		*vols = append(*vols, *vol)
		*mnts = append(*mnts, *mnt)
		idx++
		if s.ContentRef == "" {
			cmx++
		}
	}
	// Resources (likely application properties or kamelets)
	if e.Resources != nil {
		e.Resources.VisitConfigMap(func(configMap *corev1.ConfigMap) {
			switch configMap.Labels[kubernetes.ConfigMapTypeLabel] {
			case CamelPropertiesType:
				// Camel properties
				propertiesType := configMap.Labels["camel.apache.org/properties.type"]
				resName := propertiesType + ".properties"

				var mountPath string
				switch propertiesType {
				case "application":
					mountPath = filepath.Join(camel.BasePath, resName)
				case "user":
					mountPath = filepath.Join(camel.ConfDPath, resName)
				}

				if propertiesType != "" {
					refName := propertiesType + "-properties"
					vol := getVolume(refName, "configmap", configMap.Name, "application.properties", resName)
					mnt := getMount(refName, mountPath, resName, true)

					*vols = append(*vols, *vol)
					*mnts = append(*mnts, *mnt)
				} else {
					log.WithValues("Function", "trait.configureVolumesAndMounts").Infof("Warning: could not determine camel properties type %s", propertiesType)
				}
			case KameletBundleType:
				// Kamelets bundle configmap
				kameletMountPoint := configMap.Annotations[kameletMountPointAnnotation]
				refName := KameletBundleType
				vol := getVolume(refName, "configmap", configMap.Name, "", "")
				mnt := getMount(refName, kameletMountPoint, "", true)

				*vols = append(*vols, *vol)
				*mnts = append(*mnts, *mnt)
			}
		})
	}
}

// mountResources mounts resources individually by default. When projected volumes are enabled,
// resources targeting the same directory are combined into a single projected volume.
func (t *mountTrait) mountResources(
	e *Environment,
	vols *[]corev1.Volume,
	mnts *[]corev1.VolumeMount,
	icnts *[]corev1.Container,
	resources []*utilResource.Config,
) error {
	if !t.ProjectedVolumes {
		for _, conf := range resources {
			t.mountResource(vols, mnts, icnts, conf)
		}

		return nil
	}

	groups := make(map[string][]*utilResource.Config)
	var groupOrder []string
	var standalone []*utilResource.Config
	for _, conf := range resources {
		if conf.DestinationPath() == "" {
			standalone = append(standalone, conf)
			continue
		}

		mountPath := conf.DestinationPath()
		if conf.Key() != "" {
			mountPath = filepath.Dir(mountPath)
		}
		mountPath = filepath.Clean(mountPath)
		if _, exists := groups[mountPath]; !exists {
			groupOrder = append(groupOrder, mountPath)
		}
		groups[mountPath] = append(groups[mountPath], conf)
	}

	for _, conf := range standalone {
		t.mountResource(vols, mnts, icnts, conf)
	}
	for _, mountPath := range groupOrder {
		group := groups[mountPath]
		if len(group) == 1 {
			t.mountResource(vols, mnts, icnts, group[0])
			continue
		}
		if err := t.mountProjectedResources(e, vols, mnts, icnts, mountPath, group); err != nil {
			return err
		}
	}

	return nil
}

// mountProjectedResources combines ConfigMap and Secret resources into one projected volume.
// Duplicate destination paths are rejected rather than relying on Kubernetes projection precedence.
func (t *mountTrait) mountProjectedResources(
	e *Environment,
	vols *[]corev1.Volume,
	mnts *[]corev1.VolumeMount,
	icnts *[]corev1.Container,
	mountPath string,
	resources []*utilResource.Config,
) error {
	projections := make([]corev1.VolumeProjection, 0, len(resources))
	seenPaths := make(map[string]string)
	var seenPathOrder []string

	for _, conf := range resources {
		var items []corev1.KeyToPath
		var projectedPaths []string
		if conf.Key() != "" {
			fileName := filepath.Base(conf.DestinationPath())
			items = []corev1.KeyToPath{{Key: conf.Key(), Path: fileName}}
			projectedPaths = []string{fileName}
		} else {
			// Leave Items nil so newly added keys continue to be projected without
			// requiring the Integration pod to be recreated.
			keys, err := t.projectedResourceKeys(e, conf)
			if err != nil {
				return err
			}
			projectedPaths = keys
		}

		for _, projectedPath := range projectedPaths {
			for _, existingPath := range seenPathOrder {
				if projectedPath == existingPath || strings.HasPrefix(projectedPath, existingPath+"/") || strings.HasPrefix(existingPath, projectedPath+"/") {
					return fmt.Errorf("projected volume mount path %q conflicts with %q requested by %s (also requested by %s)", projectedPath, existingPath, seenPaths[existingPath], conf.String())
				}
			}
			seenPaths[projectedPath] = conf.String()
			seenPathOrder = append(seenPathOrder, projectedPath)
		}

		switch conf.StorageType() {
		case utilResource.StorageTypeConfigmap:
			projections = append(projections, corev1.VolumeProjection{
				ConfigMap: &corev1.ConfigMapProjection{
					LocalObjectReference: corev1.LocalObjectReference{Name: conf.Name()},
					Items:                items,
				},
			})
		case utilResource.StorageTypeSecret:
			projections = append(projections, corev1.VolumeProjection{
				Secret: &corev1.SecretProjection{
					LocalObjectReference: corev1.LocalObjectReference{Name: conf.Name()},
					Items:                items,
				},
			})
		default:
			return fmt.Errorf("unsupported projected resource storage type %s", conf.StorageType())
		}
	}

	volumeName, _ := sanitizeVolumeName("projected-"+filepath.Base(mountPath), vols)
	volume := corev1.Volume{
		Name: volumeName,
		VolumeSource: corev1.VolumeSource{
			Projected: &corev1.ProjectedVolumeSource{Sources: projections},
		},
	}
	volumeMount := getMount(volumeName, mountPath, "", true)
	*vols = append(*vols, volume)
	*mnts = append(*mnts, *volumeMount)
	for i := range *icnts {
		(*icnts)[i].VolumeMounts = append((*icnts)[i].VolumeMounts, *volumeMount)
	}

	return nil
}

// projectedResourceKeys returns all keys exposed by an unfiltered ConfigMap or Secret.
// Reading the keys lets us detect collisions before producing an ambiguous projection.
func (t *mountTrait) projectedResourceKeys(e *Environment, conf *utilResource.Config) ([]string, error) {
	keys := make([]string, 0)
	switch conf.StorageType() {
	case utilResource.StorageTypeConfigmap:
		configMap := &corev1.ConfigMap{}
		if err := e.Client.Get(e.Ctx, types.NamespacedName{Namespace: e.Integration.Namespace, Name: conf.Name()}, configMap); err != nil {
			return nil, fmt.Errorf("could not read ConfigMap %s for projected mount: %w", conf.Name(), err)
		}
		for key := range configMap.Data {
			keys = append(keys, key)
		}
		for key := range configMap.BinaryData {
			keys = append(keys, key)
		}
	case utilResource.StorageTypeSecret:
		secret := &corev1.Secret{}
		if err := e.Client.Get(e.Ctx, types.NamespacedName{Namespace: e.Integration.Namespace, Name: conf.Name()}, secret); err != nil {
			return nil, fmt.Errorf("could not read Secret %s for projected mount: %w", conf.Name(), err)
		}
		for key := range secret.Data {
			keys = append(keys, key)
		}
	default:
		return nil, fmt.Errorf("unsupported projected resource storage type %s", conf.StorageType())
	}
	sort.Strings(keys)

	return keys, nil
}

// mountResource add the resource to volumes and mounts and return the final path where the resource is mounted.
func (t *mountTrait) mountResource(vols *[]corev1.Volume, mnts *[]corev1.VolumeMount, icnts *[]corev1.Container, conf *utilResource.Config) string {
	refName, confName := sanitizeVolumeName(conf.Name(), vols)
	dstDir := conf.DestinationPath()
	dstFile := ""
	if conf.DestinationPath() != "" {
		if conf.Key() != "" {
			dstFile = filepath.Base(conf.DestinationPath())
		} else {
			dstFile = conf.Key()
		}
	}
	vol := getVolume(refName, string(conf.StorageType()), confName, conf.Key(), dstFile)
	mntPath := getMountPoint(confName, dstDir, string(conf.StorageType()), string(conf.ContentType()))
	readOnly := (conf.StorageType() != utilResource.StorageTypePVC)

	mnt := getMount(refName, mntPath, dstFile, readOnly)

	*vols = append(*vols, *vol)
	*mnts = append(*mnts, *mnt)

	for i := range *icnts {
		(*icnts)[i].VolumeMounts = append((*icnts)[i].VolumeMounts, *mnt)
	}

	return mnt.MountPath
}

// computeApplicationProperties is in charge to configure the configmap containing Camel application.properties.
func (t *mountTrait) computeApplicationProperties(e *Environment) (*corev1.ConfigMap, error) {
	// application properties
	applicationProperties, err := property.EncodePropertyFile(e.ApplicationProperties)
	if err != nil {
		return nil, fmt.Errorf("could not compute application properties: %w", err)
	}

	if applicationProperties != "" {
		return &corev1.ConfigMap{
			Kind:       "ConfigMap",
			APIVersion: "v1",
			Name:       e.Integration.Name + "-application-properties",
			Namespace:  e.Integration.Namespace,
			Labels: map[string]string{
				v1.IntegrationLabel:                e.Integration.Name,
				"camel.apache.org/properties.type": "application",
				kubernetes.ConfigMapTypeLabel:      CamelPropertiesType,
			},
			Data: map[string]string{
				"application.properties": applicationProperties,
			},
		}, nil
	}

	return nil, nil
}

// addSourcesProperties is in charge to add the sources in the application.properties required by Camel K Runtime.
//
//nolint:nestif
func (t *mountTrait) addSourcesProperties(e *Environment) {
	if e.ApplicationProperties == nil {
		e.ApplicationProperties = make(map[string]string)
	}
	if e.CamelCatalog.GetRuntimeProvider() == v1.RuntimeProviderPlainQuarkus {
		sourceLocationEnabled := false
		for _, s := range e.Integration.AllSources() {
			// We don't process routes embedded (native) or Kamelets
			if e.isEmbedded(s) || s.IsGeneratedFromKamelet() {
				continue
			}
			sourceLocationEnabled = true

			break
		}
		if sourceLocationEnabled {
			e.ApplicationProperties["camel.main.source-location-enabled"] = boolean.TrueString
			e.ApplicationProperties["camel.main.routes-include-pattern"] = fmt.Sprintf("file:%s/**", camel.SourcesMountPath)
		}
	} else {
		idx := 0
		for _, s := range e.Integration.AllSources() {
			// We don't process routes embedded (native) or Kamelets
			if e.isEmbedded(s) || s.IsGeneratedFromKamelet() {
				continue
			}
			srcName := strings.TrimPrefix(filepath.ToSlash(s.Name), "/")
			src := "file:" + path.Join(filepath.ToSlash(camel.SourcesMountPath), srcName)
			e.ApplicationProperties[fmt.Sprintf("camel.k.sources[%d].location", idx)] = src

			simpleName := srcName
			if strings.Contains(srcName, ".") {
				simpleName = srcName[0:strings.Index(srcName, ".")]
			}
			e.ApplicationProperties[fmt.Sprintf("camel.k.sources[%d].name", idx)] = simpleName

			for pid, p := range s.PropertyNames {
				e.ApplicationProperties[fmt.Sprintf("camel.k.sources[%d].property-names[%d]", idx, pid)] = p
			}

			if s.Type != "" {
				e.ApplicationProperties[fmt.Sprintf("camel.k.sources[%d].type", idx)] = string(s.Type)
			}
			if s.InferLanguage() != "" {
				e.ApplicationProperties[fmt.Sprintf("camel.k.sources[%d].language", idx)] = string(s.InferLanguage())
			}
			if s.Loader != "" {
				e.ApplicationProperties[fmt.Sprintf("camel.k.sources[%d].loader", idx)] = s.Loader
			}
			if s.Compression {
				e.ApplicationProperties[fmt.Sprintf("camel.k.sources[%d].compressed", idx)] = boolean.TrueString
			}

			idx++
		}
	}
}
