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

import { registerRoute, registerSidebarEntry } from '@kinvolk/headlamp-plugin/lib';
import { IntegrationList } from './components/integration/List';

registerSidebarEntry({
  parent: null,
  name: 'camel-k',
  label: 'Camel K',
  url: '/camel-k/integrations',
  icon: 'mdi:transit-connection-variant',
});

registerSidebarEntry({
  parent: 'camel-k',
  name: 'camel-k-integrations',
  label: 'Integrations',
  url: '/camel-k/integrations',
});

registerRoute({
  path: '/camel-k/integrations',
  name: 'camel-k-integrations',
  sidebar: 'camel-k-integrations',
  exact: true,
  component: () => <IntegrationList />,
});
