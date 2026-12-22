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

package integration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	v1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
	"github.com/apache/camel-k/v2/pkg/internal"
)

func TestActions(t *testing.T) {
	base := []Action{
		NewPlatformSetupAction(),
		NewInitializeAction(),
		NewBuildAction(),
		newBuildKitAction(),
		NewBuildCompleteAction(),
	}
	reconciler := reconcileIntegration{
		baseActions: append(append([]Action{}, base...), NewMonitorAction(false)),
	}

	actions := reconciler.baseActions
	require.Len(t, actions, 6)

	assert.IsType(t, &platformSetupAction{}, actions[0])
	assert.IsType(t, &initializeAction{}, actions[1])
	assert.IsType(t, &buildAction{}, actions[2])
	assert.IsType(t, &buildKitAction{}, actions[3])
	assert.IsType(t, &buildCompleteAction{}, actions[4])
	assert.IsType(t, &monitorAction{}, actions[5])
}

func TestIsIntegrationUpdated(t *testing.T) {
	now := metav1.Now()

	tests := []struct {
		name     string
		it       *v1.Integration
		previous *v1.IntegrationCondition
		next     *v1.IntegrationCondition
		expected bool
	}{
		{
			name: "should return true when transitioning to ready",
			it: &v1.Integration{
				Status: v1.IntegrationStatus{
					InitializationTimestamp: &now,
				},
			},
			previous: nil,
			next: &v1.IntegrationCondition{
				Status:          corev1.ConditionTrue,
				FirstTruthyTime: &now,
			},
			expected: true,
		},
		{
			name: "should return false when no InitializationTimestamp",
			it: &v1.Integration{
				Status: v1.IntegrationStatus{},
			},
			previous: nil,
			next: &v1.IntegrationCondition{
				Status:          corev1.ConditionTrue,
				FirstTruthyTime: &now,
			},
			expected: false,
		},
		{
			name: "should return false when already ready",
			it: &v1.Integration{
				Status: v1.IntegrationStatus{
					InitializationTimestamp: &now,
				},
			},
			previous: &v1.IntegrationCondition{
				Status:          corev1.ConditionTrue,
				FirstTruthyTime: &now,
			},
			next: &v1.IntegrationCondition{
				Status:          corev1.ConditionTrue,
				FirstTruthyTime: &now,
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isIntegrationUpdated(tt.it, tt.previous, tt.next)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestReadinessTimestampCalculation(t *testing.T) {
	initTime := metav1.NewTime(time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC))
	deployTime := metav1.NewTime(time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC))
	readyTime := metav1.NewTime(time.Date(2025, 1, 1, 12, 5, 0, 0, time.UTC))
	zeroTime := metav1.Time{}

	tests := []struct {
		name                    string
		initializationTimestamp *metav1.Time
		deploymentTimestamp     *metav1.Time
		firstTruthyTime         *metav1.Time
		expectedDuration        time.Duration
		description             string
	}{
		{
			name:                    "normal build - uses InitializationTimestamp",
			initializationTimestamp: &initTime,
			deploymentTimestamp:     nil,
			firstTruthyTime:         &readyTime,
			expectedDuration:        2*time.Hour + 5*time.Minute,
			description:             "Without DeploymentTimestamp, should use InitializationTimestamp",
		},
		{
			name:                    "dry build - uses DeploymentTimestamp",
			initializationTimestamp: &initTime,
			deploymentTimestamp:     &deployTime,
			firstTruthyTime:         &readyTime,
			expectedDuration:        5 * time.Minute,
			description:             "With DeploymentTimestamp, should use it instead of InitializationTimestamp",
		},
		{
			name:                    "DeploymentTimestamp is zero - falls back to InitializationTimestamp",
			initializationTimestamp: &initTime,
			deploymentTimestamp:     &zeroTime,
			firstTruthyTime:         &readyTime,
			expectedDuration:        2*time.Hour + 5*time.Minute,
			description:             "Zero DeploymentTimestamp should fall back to InitializationTimestamp",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := &v1.Integration{
				Status: v1.IntegrationStatus{
					InitializationTimestamp: tt.initializationTimestamp,
					DeploymentTimestamp:     tt.deploymentTimestamp,
				},
			}

			startTime := it.Status.InitializationTimestamp.Time
			if it.Status.DeploymentTimestamp != nil && !it.Status.DeploymentTimestamp.IsZero() {
				startTime = it.Status.DeploymentTimestamp.Time
			}
			duration := tt.firstTruthyTime.Sub(startTime)
			assert.Equal(t, tt.expectedDuration, duration, tt.description)
		})
	}
}

func TestDeploymentTimestampIsSet(t *testing.T) {
	tests := []struct {
		name                      string
		hasDontRunAnnotation      bool
		expectedPhase             v1.IntegrationPhase
		expectDeploymentTimestamp bool
	}{
		{
			name:                      "normal build sets DeploymentTimestamp",
			hasDontRunAnnotation:      false,
			expectedPhase:             v1.IntegrationPhaseDeploying,
			expectDeploymentTimestamp: true,
		},
		{
			name:                      "dry build does not set DeploymentTimestamp yet",
			hasDontRunAnnotation:      true,
			expectedPhase:             v1.IntegrationPhaseBuildComplete,
			expectDeploymentTimestamp: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := &v1.Integration{
				ObjectMeta: metav1.ObjectMeta{
					Annotations: map[string]string{},
				},
				Status: v1.IntegrationStatus{},
			}

			if tt.hasDontRunAnnotation {
				it.Annotations[v1.IntegrationDontRunAfterBuildAnnotation] = v1.IntegrationDontRunAfterBuildAnnotationTrueValue
			}

			if it.Annotations[v1.IntegrationDontRunAfterBuildAnnotation] == v1.IntegrationDontRunAfterBuildAnnotationTrueValue {
				it.Status.Phase = v1.IntegrationPhaseBuildComplete
			} else {
				now := metav1.Now().Rfc3339Copy()
				it.Status.DeploymentTimestamp = &now
				it.Status.Phase = v1.IntegrationPhaseDeploying
			}

			assert.Equal(t, tt.expectedPhase, it.Status.Phase)
			if tt.expectDeploymentTimestamp {
				assert.NotNil(t, it.Status.DeploymentTimestamp)
				assert.False(t, it.Status.DeploymentTimestamp.IsZero())
			} else {
				assert.Nil(t, it.Status.DeploymentTimestamp)
			}
		})
	}
}

type integrationStatusClient struct {
	internal.FakeClient
}

func (c *integrationStatusClient) Status() ctrl.SubResourceWriter {
	return c.Client.Status()
}

func newIntegrationStatusClient(t *testing.T, it *v1.Integration) *integrationStatusClient {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, v1.AddToScheme(scheme))
	tracker := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(it).
		WithObjects(it).
		Build()
	c := &integrationStatusClient{internal.FakeClient{Client: tracker}}
	require.NoError(t, c.Get(t.Context(), ctrl.ObjectKeyFromObject(it), it))
	return c
}

func TestStaleDeploymentTransitionAfterReset(t *testing.T) {
	for _, tc := range []struct{ from, to v1.IntegrationPhase }{
		{v1.IntegrationPhaseBuildComplete, v1.IntegrationPhaseDeploying},
		{v1.IntegrationPhaseDeploying, v1.IntegrationPhaseRunning},
	} {
		t.Run(string(tc.to), func(t *testing.T) {
			ctx := t.Context()
			base := v1.NewIntegration("test", "routes")
			base.Status.Phase = tc.from
			base.Status.Image = "example.org/routes:1"
			c := newIntegrationStatusClient(t, &base)
			r := reconcileIntegration{client: c}
			reset := base.DeepCopy()
			reset.Initialize()
			require.NoError(t, r.update(ctx, &base, reset, &Log))

			stale := base.DeepCopy()
			stale.Status.Phase = tc.to
			err := r.update(ctx, &base, stale, &Log)
			require.True(t, apierrors.IsConflict(err), "expected a Kubernetes conflict for the stale transition to %s, got %v", tc.to, err)

			var stored v1.Integration
			require.NoError(t, c.Get(ctx, ctrl.ObjectKeyFromObject(&base), &stored))
			assert.Equal(t, v1.IntegrationPhaseInitialization, stored.Status.Phase)
		})
	}
}

func TestBuildSubmissionSurvivesMetadataUpdate(t *testing.T) {
	ctx := t.Context()
	base := v1.NewIntegration("test", "routes")
	base.Status.Phase = v1.IntegrationPhaseBuildSubmitted
	c := newIntegrationStatusClient(t, &base)
	edited := base.DeepCopy()
	edited.Labels = map[string]string{"team": "routes"}
	require.NoError(t, c.Update(ctx, edited))

	r := reconcileIntegration{client: c}
	submitted := base.DeepCopy()
	submitted.Status.Phase = v1.IntegrationPhaseBuildRunning
	require.NoError(t, r.update(ctx, &base, submitted, &Log))
	var stored v1.Integration
	require.NoError(t, c.Get(ctx, ctrl.ObjectKeyFromObject(&base), &stored))
	assert.Equal(t, v1.IntegrationPhaseBuildRunning, stored.Status.Phase)
	assert.Equal(t, edited.Labels, stored.Labels)
}

func TestReconcileRequeuesStatusConflictWithoutWarning(t *testing.T) {
	it := v1.NewIntegration("test", "routes")
	it.Status.Phase = v1.IntegrationPhaseInitialization
	it.Spec.Git = &v1.GitConfigSpec{}
	t.Setenv("NAMESPACE", it.Namespace)
	c := newIntegrationStatusClient(t, &it)
	c.Intercept(&interceptor.Funcs{
		SubResourcePatch: func(context.Context, ctrl.Client, string, ctrl.Object, ctrl.Patch, ...ctrl.SubResourcePatchOption) error {
			return apierrors.NewConflict(v1.Resource("integrations"), it.Name, errors.New("resource version changed"))
		},
	})
	recorder := &internal.FakeRecorder{}
	r := reconcileIntegration{client: c, recorder: recorder, baseActions: []Action{NewInitializeAction()}}
	result, err := r.Reconcile(t.Context(), reconcile.Request{NamespacedName: ctrl.ObjectKeyFromObject(&it)})
	require.NoError(t, err)
	assert.Positive(t, result.RequeueAfter)
	assert.False(t, recorder.Called, "unexpected event: %s", recorder.Message)
}
