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

import { K8s, Router } from '@kinvolk/headlamp-plugin/lib';
import type { KubeObjectInterface } from '@kinvolk/headlamp-plugin/lib/k8s/cluster';

export interface IntegrationCondition {
  type: string;
  status: string;
  reason?: string;
  message?: string;
  lastTransitionTime?: string;
}

/** The subset of pkg/apis/camel/v1/integration_types.go that the list view reads. */
export interface KubeIntegration extends KubeObjectInterface {
  spec?: {
    replicas?: number;
  };
  status?: {
    phase?: string;
    conditions?: IntegrationCondition[];
    runtimeProvider?: string;
    runtimeVersion?: string;
    replicas?: number;
    integrationKit?: {
      name?: string;
    };
  };
}

export class Integration extends K8s.cluster.KubeObject<KubeIntegration> {
  static apiVersion = 'camel.apache.org/v1';
  static kind = 'Integration';
  static apiName = 'integrations';
  static isNamespaced = true;

  static get listRoute() {
    return 'camel-k-integrations';
  }

  /** Links to Headlamp's generic custom resource page until the plugin has a detail view. */
  getDetailsLink() {
    return Router.createRouteURL('customresource', {
      crd: 'integrations.camel.apache.org',
      crName: this.getName(),
      namespace: this.getNamespace(),
      cluster: this.cluster || undefined,
    });
  }

  get spec() {
    return this.jsonData.spec ?? {};
  }

  get status() {
    return this.jsonData.status ?? {};
  }

  get phase(): string {
    return this.status.phase ?? '';
  }

  get ready(): string {
    return this.status.conditions?.find(condition => condition.type === 'Ready')?.status ?? '';
  }

  get runtime(): string {
    return [this.status.runtimeProvider, this.status.runtimeVersion].filter(Boolean).join(' ');
  }

  /** Current and desired replicas. The operator only reports the former once it monitors Pods. */
  get replicas(): string {
    return `${this.status.replicas ?? '-'} / ${this.spec.replicas ?? '-'}`;
  }

  get kitName(): string {
    return this.status.integrationKit?.name ?? '';
  }
}
