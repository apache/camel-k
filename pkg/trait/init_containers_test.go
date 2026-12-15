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
	"strings"
	"testing"

	v1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
	"github.com/apache/camel-k/v2/pkg/apis/camel/v1/trait"
	"github.com/apache/camel-k/v2/pkg/internal"
	"github.com/apache/camel-k/v2/pkg/platform"
	"github.com/apache/camel-k/v2/pkg/util/camel"
	"github.com/apache/camel-k/v2/pkg/util/defaults"
	"github.com/apache/camel-k/v2/pkg/util/kubernetes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func TestParseInitContainerNoIntegration(t *testing.T) {
	environment := Environment{
		Resources: kubernetes.NewCollection(),
	}
	initCont := newInitContainersTrait()
	configured, condition, err := initCont.Configure(&environment)
	assert.False(t, configured, "Should not be configured, Integration is nil")
	assert.Nil(t, condition, "should be nil")
	assert.Nil(t, err, "should be nil")
}

func TestParseInitContainerShouldFail(t *testing.T) {
	environment := Environment{
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"not a valid format",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.False(t, configured, "Should not be configured, there's an error")
	assert.Nil(t, condition)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), `could not parse init container task "not a valid format"`)
}

func TestParseInitContainerOK(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"agent;my-agent-image:1.2.3;echo \"hello\"",
				"more thing;my-image;echo \"hello\" && something else",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.True(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
	require.Len(t, initCont.tasks, 2)
	assert.Equal(t, "agent", initCont.tasks[0].name)
	assert.Equal(t, "my-agent-image:1.2.3", initCont.tasks[0].image)
	assert.Equal(t, "echo \"hello\"", initCont.tasks[0].command)
	assert.Equal(t, "more thing", initCont.tasks[1].name)
	assert.Equal(t, "my-image", initCont.tasks[1].image)
	assert.Equal(t, "echo \"hello\" && something else", initCont.tasks[1].command)
}

func TestParseInitContainerDefault(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	initCont := initContainersTrait{}
	configured, condition, err := initCont.Configure(&environment)
	assert.False(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
}

func TestApplyInitContainerOK(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	environment.Resources.Add(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	})
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"agent;my-agent-image:1.2.3;echo hello",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.True(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
	err = initCont.Apply(&environment)
	require.Nil(t, err)
	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)
	assert.Equal(t, "agent", deploy.Spec.Template.Spec.InitContainers[0].Name)
	assert.Equal(t, "my-agent-image:1.2.3", deploy.Spec.Template.Spec.InitContainers[0].Image)
	assert.Equal(t, []string{"echo", "hello"}, deploy.Spec.Template.Spec.InitContainers[0].Command)
	assert.NotEqual(t, ptr.To(corev1.ContainerRestartPolicyAlways), deploy.Spec.Template.Spec.InitContainers[0].RestartPolicy)
}

func TestApplyInitContainerSidecarOK(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	environment.Resources.Add(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	})
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			SidecarTasks: []string{
				"agent;my-agent-image:1.2.3;echo hello",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.True(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
	err = initCont.Apply(&environment)
	require.Nil(t, err)
	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)
	assert.Equal(t, "agent", deploy.Spec.Template.Spec.InitContainers[0].Name)
	assert.Equal(t, "my-agent-image:1.2.3", deploy.Spec.Template.Spec.InitContainers[0].Image)
	assert.Equal(t, []string{"echo", "hello"}, deploy.Spec.Template.Spec.InitContainers[0].Command)
	assert.Equal(t, ptr.To(corev1.ContainerRestartPolicyAlways), deploy.Spec.Template.Spec.InitContainers[0].RestartPolicy)
}

func TestApplyInitContainerAndSidecarOK(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	environment.Resources.Add(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	})
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			SidecarTasks: []string{
				"sidecar;my-agent-image:1.2.3;echo sidecar",
			},
			InitTasks: []string{
				"init;my-agent-image:3.2.1;echo init",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.True(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
	err = initCont.Apply(&environment)
	require.Nil(t, err)
	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 2)
	assert.Contains(t, deploy.Spec.Template.Spec.InitContainers, corev1.Container{
		Name:          "sidecar",
		Image:         "my-agent-image:1.2.3",
		Command:       []string{"echo", "sidecar"},
		RestartPolicy: ptr.To(corev1.ContainerRestartPolicyAlways),
	})
	assert.Contains(t, deploy.Spec.Template.Spec.InitContainers, corev1.Container{
		Name:          "init",
		Image:         "my-agent-image:3.2.1",
		Command:       []string{"echo", "init"},
		RestartPolicy: nil,
	})
}

func TestParseTasks(t *testing.T) {
	trait := &initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks:    []string{"name;image;init-command"},
			SidecarTasks: []string{"name;image;sidecar-command;done"},
		},
	}

	trait.parseTasks()
	assert.Contains(t, trait.tasks, containerTask{
		name:      "name",
		image:     "image",
		command:   "init-command",
		isSidecar: false,
	})
	assert.Contains(t, trait.tasks, containerTask{
		name:      "name",
		image:     "image",
		command:   "sidecar-command;done",
		isSidecar: true,
	})
}

func applyInitContainerWithAgents(t *testing.T, expectedImage string) {
	t.Helper()
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-it",
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	}
	catalog, _ := camel.DefaultCatalog()
	traitCatalog := NewCatalog(nil)
	fakeClient, _ := internal.NewFakeClient(deployment)
	environment := Environment{
		Client:       fakeClient,
		CamelCatalog: catalog,
		Catalog:      traitCatalog,
		Resources:    kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Spec: v1.IntegrationSpec{
				Traits: v1.Traits{
					JVM: &trait.JVMTrait{
						Agents: []string{"my-agent;my-url", "my-agent-2;my-url-2;k=v"},
					},
				},
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
		Platform: pl,
	}
	environment.Resources.Add(deployment)
	_, _, err := traitCatalog.apply(&environment)

	require.NoError(t, err)

	require.Nil(t, err)
	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)
	assert.Equal(t, defaultAgentInitContainerName, deploy.Spec.Template.Spec.InitContainers[0].Name)
	assert.Equal(t, expectedImage, deploy.Spec.Template.Spec.InitContainers[0].Image)
	assert.Equal(t, []string{"curl"}, deploy.Spec.Template.Spec.InitContainers[0].Command)
	assert.Equal(t, []string{
		"-o", "/agents/my-agent.jar", "my-url", "-o", "/agents/my-agent-2.jar", "my-url-2"},
		deploy.Spec.Template.Spec.InitContainers[0].Args)
	assert.NotEqual(t, ptr.To(corev1.ContainerRestartPolicyAlways), deploy.Spec.Template.Spec.InitContainers[0].RestartPolicy)
}

func TestApplyInitContainerWithAgents(t *testing.T) {
	operatorImage := platform.OperatorImage
	platform.OperatorImage = "my-registry/camel-k-operator:1.2.3"
	t.Cleanup(func() { platform.OperatorImage = operatorImage })

	applyInitContainerWithAgents(t, "my-registry/camel-k-operator:1.2.3")
}

func TestApplyInitContainerWithAgentsFallbackToBaseImage(t *testing.T) {
	operatorImage := platform.OperatorImage
	platform.OperatorImage = ""
	t.Cleanup(func() { platform.OperatorImage = operatorImage })

	applyInitContainerWithAgents(t, defaults.BaseImage())
}

func TestApplyInitContainerWithCACert(t *testing.T) {
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-it",
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	}
	catalog, _ := camel.DefaultCatalog()
	traitCatalog := NewCatalog(nil)
	fakeClient, _ := internal.NewFakeClient(deployment)
	environment := Environment{
		Client:       fakeClient,
		CamelCatalog: catalog,
		Catalog:      traitCatalog,
		Resources:    kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Spec: v1.IntegrationSpec{
				Traits: v1.Traits{
					JVM: &trait.JVMTrait{
						CACertificates: []trait.CACertConfig{
							{CertPath: "/etc/camel/conf.d/_secrets/my-ca/ca.crt"},
						},
						TruststorePasswordPath: "/etc/camel/conf.d/_secrets/truststore-pass/password",
					},
				},
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
		Platform: pl,
	}
	environment.Resources.Add(deployment)
	_, _, err := traitCatalog.apply(&environment)

	require.NoError(t, err)

	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)
	initContainer := deploy.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, "generate-truststore", initContainer.Name)
	assert.Equal(t, defaults.BaseImage(), initContainer.Image)

	assert.Contains(t, initContainer.Command[0], "keytool")
}

func TestApplyInitContainerWithMultipleCACerts(t *testing.T) {
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-it",
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	}
	catalog, _ := camel.DefaultCatalog()
	traitCatalog := NewCatalog(nil)
	fakeClient, _ := internal.NewFakeClient(deployment)
	environment := Environment{
		Client:       fakeClient,
		CamelCatalog: catalog,
		Catalog:      traitCatalog,
		Resources:    kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Spec: v1.IntegrationSpec{
				Traits: v1.Traits{
					JVM: &trait.JVMTrait{
						CACertificates: []trait.CACertConfig{
							{CertPath: "/etc/camel/conf.d/_secrets/ca1/ca.crt"},
							{CertPath: "/etc/camel/conf.d/_secrets/ca2/ca.crt"},
							{CertPath: "/etc/camel/conf.d/_secrets/ca3/ca.crt"},
						},
						TruststorePasswordPath: "/etc/camel/conf.d/_secrets/truststore/password",
					},
				},
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
		Platform: pl,
	}
	environment.Resources.Add(deployment)
	_, _, err := traitCatalog.apply(&environment)

	require.NoError(t, err)

	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)
	initContainer := deploy.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, "generate-truststore", initContainer.Name)
	assert.Equal(t, defaults.BaseImage(), initContainer.Image)

	commandStr := strings.Join(initContainer.Command, " ")
	assert.Contains(t, commandStr, "/bin/bash")
	assert.Contains(t, commandStr, "keytool")
	assert.Contains(t, commandStr, "custom-ca-0")
	assert.Contains(t, commandStr, "custom-ca-1")
	assert.Contains(t, commandStr, "custom-ca-2")
	assert.Contains(t, commandStr, "/etc/camel/conf.d/_secrets/ca1/ca.crt")
	assert.Contains(t, commandStr, "/etc/camel/conf.d/_secrets/ca2/ca.crt")
	assert.Contains(t, commandStr, "/etc/camel/conf.d/_secrets/ca3/ca.crt")
	assert.Contains(t, commandStr, "&&")

	truststorePasswordCount := strings.Count(commandStr, "/etc/camel/conf.d/_secrets/truststore/password")
	assert.Equal(t, 3, truststorePasswordCount, "All 3 keytool commands should use the truststore password")
}

func TestApplyInitContainerWithCACertsBackwardCompatibility(t *testing.T) {
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-it",
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	}
	catalog, _ := camel.DefaultCatalog()
	traitCatalog := NewCatalog(nil)
	fakeClient, _ := internal.NewFakeClient(deployment)
	environment := Environment{
		Client:       fakeClient,
		CamelCatalog: catalog,
		Catalog:      traitCatalog,
		Resources:    kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Spec: v1.IntegrationSpec{
				Traits: v1.Traits{
					JVM: &trait.JVMTrait{
						CACertificates: []trait.CACertConfig{
							{CertPath: "/etc/camel/conf.d/_secrets/ca1/ca.crt"},
						},
						TruststorePasswordPath: "/etc/camel/conf.d/_secrets/truststore/password",
						CACert:                 "/etc/camel/conf.d/_secrets/ca2/ca.crt",
						CACertPassword:         "/etc/camel/conf.d/_secrets/pass2/password",
					},
				},
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
		Platform: pl,
	}
	environment.Resources.Add(deployment)
	_, _, err := traitCatalog.apply(&environment)

	require.NoError(t, err)

	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)
	initContainer := deploy.Spec.Template.Spec.InitContainers[0]

	commandStr := strings.Join(initContainer.Command, " ")
	assert.Contains(t, commandStr, "/etc/camel/conf.d/_secrets/ca1/ca.crt")
	assert.Contains(t, commandStr, "/etc/camel/conf.d/_secrets/ca2/ca.crt")
}

func TestApplyInitContainerWithBaseTruststore(t *testing.T) {
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-it",
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	}
	catalog, _ := camel.DefaultCatalog()
	traitCatalog := NewCatalog(nil)
	fakeClient, _ := internal.NewFakeClient(deployment)
	environment := Environment{
		Client:       fakeClient,
		CamelCatalog: catalog,
		Catalog:      traitCatalog,
		Resources:    kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Spec: v1.IntegrationSpec{
				Traits: v1.Traits{
					JVM: &trait.JVMTrait{
						CACertificates: []trait.CACertConfig{
							{CertPath: "/etc/camel/conf.d/_secrets/my-ca/ca.crt"},
						},
						BaseTruststore: &trait.BaseTruststore{
							TruststorePath: "/opt/java/openjdk/lib/security/cacerts",
							PasswordPath:   "/etc/camel/conf.d/_secrets/base-truststore-pass/password",
						},
					},
				},
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
		Platform: pl,
	}
	environment.Resources.Add(deployment)
	_, _, err := traitCatalog.apply(&environment)

	require.NoError(t, err)

	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)

	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)
	initContainer := deploy.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, "generate-truststore", initContainer.Name)

	commandStr := strings.Join(initContainer.Command, " ")
	assert.Contains(t, commandStr, "/bin/bash")

	assert.Contains(t, commandStr, "cp /opt/java/openjdk/lib/security/cacerts")
	assert.NotContains(t, commandStr, "keytool -storepasswd")
	assert.Contains(t, commandStr, "keytool -importcert")
	assert.Contains(t, commandStr, "-storepass:file /etc/camel/conf.d/_secrets/base-truststore-pass/password")
	assert.Contains(t, commandStr, "/etc/camel/conf.d/_secrets/my-ca/ca.crt")
	assert.Contains(t, commandStr, "&&")
}

func TestParseInitContainerWithResources(t *testing.T) {
	trait := &initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"name=myinit;image=myimg;command=mycmd;request-cpu=100m;limit-cpu=200m;request-memory=128Mi;limit-memory=256Mi",
			},
		},
	}

	configured, err := trait.parseTasks()
	assert.True(t, configured)
	require.Nil(t, err)
	require.Len(t, trait.tasks, 1)

	task := trait.tasks[0]
	assert.Equal(t, "myinit", task.name)
	assert.Equal(t, "myimg", task.image)
	assert.Equal(t, "mycmd", task.command)
	assert.False(t, task.isSidecar)
	assert.Equal(t, "100m", task.requestCPU)
	assert.Equal(t, "200m", task.limitCPU)
	assert.Equal(t, "128Mi", task.requestMemory)
	assert.Equal(t, "256Mi", task.limitMemory)
}

func TestParseSidecarContainerWithResources(t *testing.T) {
	trait := &initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			SidecarTasks: []string{
				"name=logger;image=fluentd;command=start;request-cpu=250m;limit-cpu=500m;request-memory=64Mi;limit-memory=128Mi",
			},
		},
	}

	configured, err := trait.parseTasks()
	assert.True(t, configured)
	require.Nil(t, err)
	require.Len(t, trait.tasks, 1)

	task := trait.tasks[0]
	assert.Equal(t, "logger", task.name)
	assert.Equal(t, "fluentd", task.image)
	assert.Equal(t, "start", task.command)
	assert.True(t, task.isSidecar)
	assert.Equal(t, "250m", task.requestCPU)
	assert.Equal(t, "500m", task.limitCPU)
	assert.Equal(t, "64Mi", task.requestMemory)
	assert.Equal(t, "128Mi", task.limitMemory)
}

func TestParseInitContainerPartialResources(t *testing.T) {
	trait := &initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"name=myinit;image=myimg;command=mycmd;request-cpu=100m;limit-memory=256Mi",
			},
		},
	}

	configured, err := trait.parseTasks()
	assert.True(t, configured)
	require.Nil(t, err)
	require.Len(t, trait.tasks, 1)

	task := trait.tasks[0]
	assert.Equal(t, "100m", task.requestCPU)
	assert.Equal(t, "", task.limitCPU)
	assert.Equal(t, "", task.requestMemory)
	assert.Equal(t, "256Mi", task.limitMemory)
}

func TestParseInitContainerInvalidResource(t *testing.T) {
	trait := &initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"name=myinit;image=myimg;command=mycmd;request-cpu=abc",
			},
		},
	}

	configured, err := trait.parseTasks()
	assert.False(t, configured)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "invalid request-cpu value")
	assert.Contains(t, err.Error(), `"abc"`)
}

func TestParseInitContainerMixedFormat(t *testing.T) {
	trait := &initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"my-task;my-image;my-command;request-cpu=123m;limit-memory=256Mi",
			},
		},
	}

	configured, err := trait.parseTasks()
	assert.True(t, configured)
	require.Nil(t, err)
	require.Len(t, trait.tasks, 1)

	task := trait.tasks[0]
	assert.Equal(t, "my-task", task.name)
	assert.Equal(t, "my-image", task.image)
	assert.Equal(t, "my-command", task.command)
	assert.False(t, task.isSidecar)
	assert.Equal(t, "123m", task.requestCPU)
	assert.Equal(t, "", task.requestMemory)
	assert.Equal(t, "", task.limitCPU)
	assert.Equal(t, "256Mi", task.limitMemory)
}

func TestApplyInitContainerMixedFormat(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	environment.Resources.Add(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	})
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"my-task;my-image;my-command;request-cpu=123m;limit-memory=256Mi",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.True(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
	err = initCont.Apply(&environment)
	require.Nil(t, err)

	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)
	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)

	container := deploy.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, "my-task", container.Name)
	assert.Equal(t, "my-image", container.Image)

	expectedResources := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU: resource.MustParse("123m"),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceMemory: resource.MustParse("256Mi"),
		},
	}
	assert.Equal(t, expectedResources, container.Resources)
}

func TestApplyInitContainerWithResources(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	environment.Resources.Add(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	})
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"name=myinit;image=myimg;command=mycmd;request-cpu=100m;limit-cpu=200m;request-memory=128Mi;limit-memory=256Mi",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.True(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
	err = initCont.Apply(&environment)
	require.Nil(t, err)

	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)
	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)

	container := deploy.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, "myinit", container.Name)

	expectedResources := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("100m"),
			corev1.ResourceMemory: resource.MustParse("128Mi"),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("200m"),
			corev1.ResourceMemory: resource.MustParse("256Mi"),
		},
	}
	assert.Equal(t, expectedResources, container.Resources)
}

func TestApplyInitContainerWithoutResources(t *testing.T) {
	environment := Environment{
		Catalog:   NewCatalog(nil),
		Resources: kubernetes.NewCollection(),
		Integration: &v1.Integration{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-it",
			},
			Status: v1.IntegrationStatus{
				Phase: v1.IntegrationPhaseRunning,
			},
		},
	}
	environment.Resources.Add(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{
				v1.IntegrationLabel: "my-it",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{},
			},
		},
	})
	initCont := initContainersTrait{
		InitContainersTrait: trait.InitContainersTrait{
			InitTasks: []string{
				"myinit;myimg;mycmd",
			},
		},
	}
	configured, condition, err := initCont.Configure(&environment)
	assert.True(t, configured)
	assert.Nil(t, condition)
	require.Nil(t, err)
	err = initCont.Apply(&environment)
	require.Nil(t, err)

	deploy := environment.Resources.GetDeploymentForIntegration(environment.Integration)
	require.NotNil(t, deploy)
	require.Len(t, deploy.Spec.Template.Spec.InitContainers, 1)

	container := deploy.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, "myinit", container.Name)
	// Old format without resources should result in nil/empty Resources
	assert.Nil(t, container.Resources.Requests)
	assert.Nil(t, container.Resources.Limits)
}
