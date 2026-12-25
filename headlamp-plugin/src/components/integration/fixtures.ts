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

import type { KubeIntegration } from '../../resources/integration';

/** Written by hand from the API types, not captured from a cluster. */
function integration(
  name: string,
  spec: KubeIntegration['spec'],
  status?: KubeIntegration['status']
): KubeIntegration {
  return {
    apiVersion: 'camel.apache.org/v1',
    kind: 'Integration',
    metadata: {
      name,
      namespace: 'default',
      uid: name,
      resourceVersion: '1',
      creationTimestamp: '2026-12-01T10:00:00Z',
    },
    spec,
    status,
  } as KubeIntegration;
}

export const integrations: KubeIntegration[] = [
  integration(
    'timer-to-log',
    { replicas: 2 },
    {
      phase: 'Running',
      conditions: [{ type: 'Ready', status: 'True', reason: 'DeploymentReady' }],
      runtimeProvider: 'quarkus',
      runtimeVersion: '3.15.3',
      replicas: 1,
      integrationKit: { name: 'kit-d1a2b3c4' },
    }
  ),
  integration(
    'orders-to-kafka',
    { replicas: 1 },
    { phase: 'Building Kit', runtimeProvider: 'quarkus', runtimeVersion: '3.15.3' }
  ),
  integration(
    'broken-route',
    { replicas: 1 },
    {
      phase: 'Error',
      conditions: [
        { type: 'IntegrationPlatformAvailable', status: 'True' },
        { type: 'Ready', status: 'False', reason: 'InitializationFailed' },
      ],
    }
  ),
  integration('future-phase', { replicas: 1 }, { phase: 'Some New Phase' }),
  integration('just-created', { replicas: 1 }),
];
