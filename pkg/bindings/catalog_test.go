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

package bindings

import (
	"context"
	"fmt"
	"testing"

	v1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
	camelclient "github.com/apache/camel-k/v2/pkg/client"
	"github.com/apache/camel-k/v2/pkg/internal"
	authv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/stretchr/testify/require"
)

// interceptCrossNamespaceSAR intercepts SubjectAccessReview creations on the fake client
// to simulate RBAC checks for cross-namespace Kamelet tests, allowing only the
// default/cross-ns-sa ServiceAccount to get any Kamelet except "restricted-kamelet".
func interceptCrossNamespaceSAR(c camelclient.Client) {
	c.(*internal.FakeClient).Intercept(&interceptor.Funcs{
		Create: func(ctx context.Context, client ctrl.WithWatch, obj ctrl.Object, opts ...ctrl.CreateOption) error {
			if sar, ok := obj.(*authv1.SubjectAccessReview); ok {
				ra := sar.Spec.ResourceAttributes
				sar.Status.Allowed = sar.Spec.User == "system:serviceaccount:default:cross-ns-sa" &&
					ra.Verb == "get" && ra.Resource == "kamelets" && ra.Name != "restricted-kamelet"
				sar.Status.Reason = "mocked"
				return nil
			}
			return client.Create(ctx, obj, opts...)
		},
	})
}

func TestValidateEndpoint(t *testing.T) {
	testcases := []struct {
		name              string
		namespace         string
		operatorNamespace string
		endpoint          v1.Endpoint
	}{
		{
			name:      "kamelet-ref",
			namespace: "test",
			endpoint: v1.Endpoint{
				Ref: &corev1.ObjectReference{
					Kind:       v1.KameletKind,
					APIVersion: v1.SchemeGroupVersion.String(),
					Name:       "foo-kamelet",
				},
			},
		},
		{
			name:      "kamelet-ref-in-namespace",
			namespace: "test",
			endpoint: v1.Endpoint{
				Ref: &corev1.ObjectReference{
					Kind:       v1.KameletKind,
					Namespace:  "test",
					APIVersion: v1.SchemeGroupVersion.String(),
					Name:       "foo-kamelet",
				},
			},
		},
		{
			name:              "kamelet-ref-in-operator-namespace",
			namespace:         "test",
			operatorNamespace: "global",
			endpoint: v1.Endpoint{
				Ref: &corev1.ObjectReference{
					Kind:       v1.KameletKind,
					Namespace:  "global",
					APIVersion: v1.SchemeGroupVersion.String(),
					Name:       "foo-kamelet",
				},
			},
		},
		{
			name:      "it-ref",
			namespace: "test",
			endpoint: v1.Endpoint{
				Ref: &corev1.ObjectReference{
					Kind:       v1.IntegrationKind,
					APIVersion: v1.SchemeGroupVersion.String(),
					Name:       "foo-it",
				},
			},
		},
		{
			name:      "pipe-ref",
			namespace: "test",
			endpoint: v1.Endpoint{
				Ref: &corev1.ObjectReference{
					Kind:       v1.PipeKind,
					APIVersion: v1.SchemeGroupVersion.String(),
					Name:       "foo-pipe",
				},
			},
		},
	}

	for i, tc := range testcases {
		t.Run(fmt.Sprintf("test-%d-%s", i, tc.name), func(t *testing.T) {

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			client, err := internal.NewFakeClient()
			require.NoError(t, err)
			interceptCrossNamespaceSAR(client)

			bindingContext := BindingContext{
				Ctx:       ctx,
				Client:    client,
				Namespace: tc.namespace,
			}
			if tc.operatorNamespace != "" {
				// special privileges required for cross namespace
				bindingContext.ServiceAccountName = "cross-ns-sa"
				bindingContext.Namespace = "default"
			}

			err = validateEndpoint(bindingContext, tc.endpoint)
			require.NoError(t, err)
		})
	}
}

func TestValidateEndpointErrorRefURI(t *testing.T) {
	uri := "log:info"

	endpoint := v1.Endpoint{
		URI: &uri,
		Ref: &corev1.ObjectReference{
			Kind:       v1.KameletKind,
			APIVersion: v1.SchemeGroupVersion.String(),
			Name:       "foo-kamelet",
		},
	}

	bindingContext := BindingContext{
		Namespace: "default",
	}

	err := validateEndpoint(bindingContext, endpoint)
	require.Error(t, err)
	require.Equal(t, "cannot use both ref and URI to specify an endpoint: only one of them should be used", err.Error())
}

func TestValidateEndpointKameletCrossNS(t *testing.T) {
	client, err := internal.NewFakeClient()
	require.NoError(t, err)
	interceptCrossNamespaceSAR(client)

	endpoint := v1.Endpoint{
		Ref: &corev1.ObjectReference{
			Kind:       v1.KameletKind,
			APIVersion: v1.SchemeGroupVersion.String(),
			Name:       "foo-kamelet",
			Namespace:  "kamelet-ns",
		},
	}

	bindingContext := BindingContext{
		Namespace:          "default",
		Client:             client,
		Ctx:                context.Background(),
		ServiceAccountName: "cross-ns-sa",
	}

	err = validateEndpoint(bindingContext, endpoint)
	require.NoError(t, err)
}

func TestValidateEndpointKameletCrossNSDeniedResource(t *testing.T) {
	client, err := internal.NewFakeClient()
	require.NoError(t, err)
	interceptCrossNamespaceSAR(client)

	endpoint := v1.Endpoint{
		Ref: &corev1.ObjectReference{
			Kind:       v1.KameletKind,
			APIVersion: v1.SchemeGroupVersion.String(),
			Name:       "restricted-kamelet",
			Namespace:  "kamelet-ns",
		},
	}

	bindingContext := BindingContext{
		Namespace:          "default",
		Client:             client,
		Ctx:                context.Background(),
		ServiceAccountName: "cross-ns-sa",
	}

	err = validateEndpoint(bindingContext, endpoint)
	require.Error(t, err)
	require.Equal(t, "cross-namespace Pipe reference authorization denied for the ServiceAccount cross-ns-sa"+
		" and resources kamelets", err.Error())
}

func TestValidateEndpointKameletCrossNSNoSA(t *testing.T) {
	client, err := internal.NewFakeClient()
	require.NoError(t, err)
	interceptCrossNamespaceSAR(client)

	endpoint := v1.Endpoint{
		Ref: &corev1.ObjectReference{
			Kind:       v1.KameletKind,
			APIVersion: v1.SchemeGroupVersion.String(),
			Name:       "foo-kamelet",
			Namespace:  "kamelet-ns",
		},
	}

	bindingContext := BindingContext{
		Namespace: "default",
		Client:    client,
		Ctx:       context.Background(),
	}

	err = validateEndpoint(bindingContext, endpoint)
	require.Error(t, err)
	require.Equal(t, "you must to use an authorized ServiceAccount to access cross-namespace resources kamelets. "+
		"Set it in the Pipe spec accordingly", err.Error())
}

func TestValidateEndpointKameletCrossNSDenied(t *testing.T) {
	client, err := internal.NewFakeClient()
	require.NoError(t, err)
	interceptCrossNamespaceSAR(client)

	endpoint := v1.Endpoint{
		Ref: &corev1.ObjectReference{
			Kind:       v1.KameletKind,
			APIVersion: v1.SchemeGroupVersion.String(),
			Name:       "foo-kamelet",
			Namespace:  "kamelet-ns",
		},
	}

	bindingContext := BindingContext{
		Namespace:          "default",
		Client:             client,
		Ctx:                context.Background(),
		ServiceAccountName: "my-sa",
	}

	err = validateEndpoint(bindingContext, endpoint)
	require.Error(t, err)
	require.Equal(t, "cross-namespace Pipe reference authorization denied for the ServiceAccount my-sa"+
		" and resources kamelets", err.Error())
}
