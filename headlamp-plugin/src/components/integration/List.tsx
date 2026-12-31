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

import { useTranslation } from '@kinvolk/headlamp-plugin/lib';
import { ResourceListView } from '@kinvolk/headlamp-plugin/lib/components/common';
import { Integration } from '../../resources/integration';
import { CamelKInstallCheck } from '../common/CamelKInstallCheck';
import { PhaseLabel } from '../common/PhaseLabel';

export function IntegrationList() {
  const { t } = useTranslation();

  return (
    <CamelKInstallCheck>
      {/* The POC is read-only: no create button, no edit or delete actions. */}
      <ResourceListView
        title={t('Integrations')}
        resourceClass={Integration}
        headerProps={{ titleSideActions: [] }}
        enableRowActions={false}
        enableRowSelection={false}
        columns={[
          'name',
          'namespace',
          'cluster',
          {
            id: 'phase',
            label: t('Phase'),
            filterVariant: 'multi-select',
            getValue: integration => integration.phase,
            render: integration => <PhaseLabel phase={integration.phase} />,
          },
          {
            id: 'ready',
            label: t('Ready'),
            getValue: integration => integration.ready || '-',
          },
          {
            id: 'runtime',
            label: t('Runtime'),
            getValue: integration => integration.runtime || '-',
          },
          {
            id: 'replicas',
            label: t('Replicas'),
            getValue: integration => integration.replicas,
          },
          {
            id: 'kit',
            label: t('Kit'),
            getValue: integration => integration.kitName || '-',
          },
          'age',
        ]}
      />
    </CamelKInstallCheck>
  );
}
