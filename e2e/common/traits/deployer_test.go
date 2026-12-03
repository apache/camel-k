//go:build integration
// +build integration

// To enable compilation of this file in Goland, go to "Settings -> Go -> Vendoring & Build Tags -> Custom Tags" and add "integration"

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

package common

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"

	. "github.com/apache/camel-k/v2/e2e/support"
	v1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
)

func TestDeployerRollsBackFailedIntegrationUpgrade(t *testing.T) {
	t.Parallel()

	WithNewTestNamespace(t, func(ctx context.Context, g *WithT, ns string) {
		name := RandomizedSuffixName("rollback")

		// Start with a working generation and a valid Service so both resources
		// can be checked after the failed upgrade.
		g.Expect(KamelRun(t, ctx, ns, "files/Java.java", "--name", name,
			"-t", "container.ports=hello;8085",
			"-t", "service.ports=hello;85;8085",
		).Execute()).To(Succeed())
		g.Eventually(IntegrationConditionStatus(t, ctx, ns, name, v1.IntegrationConditionReady), TestTimeoutMedium).
			Should(Equal(corev1.ConditionTrue))
		g.Eventually(IntegrationPodPhase(t, ctx, ns, name)).
			Should(Equal(corev1.PodRunning))

		var previousGeneration string
		g.Eventually(func() string {
			deployment := Deployment(t, ctx, ns, name)()
			if deployment == nil {
				return ""
			}

			previousGeneration = deployment.Labels[v1.IntegrationGenerationLabel]

			return previousGeneration
		}, TestTimeoutMedium).ShouldNot(BeEmpty())

		var previousServicePorts []corev1.ServicePort
		g.Eventually(func() int32 {
			service := Service(t, ctx, ns, name)()
			if service == nil || len(service.Spec.Ports) == 0 {
				return 0
			}

			previousServicePorts = append([]corev1.ServicePort(nil), service.Spec.Ports...)

			return service.Spec.Ports[0].Port
		}, TestTimeoutMedium).Should(Equal(int32(85)))
		// The container trait also adds its managed HTTP Service port.
		g.Expect(previousServicePorts).To(HaveLen(2))

		// This Service port is rejected by the API server after the Deployment
		// has been updated, so rollback must restore both previous resources.
		g.Expect(KamelRun(t, ctx, ns, "files/Java.java", "--name", name,
			"-t", "container.ports=hello;8085",
			"-t", "service.ports=hello;70000;8085",
		).Execute()).To(Succeed())

		g.Eventually(IntegrationPhase(t, ctx, ns, name), TestTimeoutMedium).
			Should(Equal(v1.IntegrationPhaseError))
		g.Eventually(IntegrationConditionStatus(t, ctx, ns, name, v1.IntegrationConditionReady), TestTimeoutMedium).
			Should(Equal(corev1.ConditionFalse))
		g.Eventually(func() string {
			condition := IntegrationCondition(t, ctx, ns, name, v1.IntegrationConditionReady)()
			if condition == nil {
				return ""
			}

			return condition.Message
		}, TestTimeoutMedium).Should(ContainSubstring("previous generation has been preserved"))

		g.Eventually(func() string {
			deployment := Deployment(t, ctx, ns, name)()
			if deployment == nil {
				return ""
			}

			return deployment.Labels[v1.IntegrationGenerationLabel]
		}, TestTimeoutMedium).Should(Equal(previousGeneration))

		g.Eventually(func() []corev1.ServicePort {
			service := Service(t, ctx, ns, name)()
			if service == nil {
				return nil
			}

			return service.Spec.Ports
		}, TestTimeoutMedium).Should(Equal(previousServicePorts))

		// Restoring the Deployment recreates its pod; wait until the previous
		// generation is serving again before considering the rollback complete.
		g.Eventually(IntegrationPodPhase(t, ctx, ns, name), TestTimeoutMedium).
			Should(Equal(corev1.PodRunning))
		g.Eventually(IntegrationLogs(t, ctx, ns, name)).
			Should(ContainSubstring("Magicstring!"))
	})
}
