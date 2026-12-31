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

import store from '@kinvolk/headlamp-plugin/lib/redux/stores/store';
import { Meta, StoryObj } from '@storybook/react';
import { http, HttpResponse } from 'msw';
import { SnackbarProvider } from 'notistack';
import { Provider } from 'react-redux';
import { MemoryRouter } from 'react-router-dom';
import { integrations } from './fixtures';
import { IntegrationList } from './List';

const api = 'http://localhost:4466/apis/camel.apache.org/v1';

const installed = http.get(api, () => HttpResponse.json({ kind: 'APIResourceList' }));

function list(items: typeof integrations) {
  return http.get(`${api}/integrations`, () =>
    HttpResponse.json({ kind: 'IntegrationList', metadata: { resourceVersion: '1' }, items })
  );
}

const meta: Meta<typeof IntegrationList> = {
  title: 'camel-k/IntegrationList',
  component: IntegrationList,
  decorators: [
    Story => (
      <Provider store={store}>
        <SnackbarProvider>
          <MemoryRouter>
            <Story />
          </MemoryRouter>
        </SnackbarProvider>
      </Provider>
    ),
  ],
};
export default meta;

type Story = StoryObj<typeof IntegrationList>;

export const Default: Story = {
  parameters: { msw: { handlers: { story: [installed, list(integrations)] } } },
};

export const Empty: Story = {
  parameters: { msw: { handlers: { story: [installed, list([])] } } },
};

export const Forbidden: Story = {
  parameters: {
    msw: {
      handlers: {
        story: [
          installed,
          http.get(`${api}/integrations`, () =>
            HttpResponse.json({ message: 'integrations is forbidden' }, { status: 403 })
          ),
        ],
      },
    },
  },
};

export const NotInstalled: Story = {
  parameters: {
    msw: { handlers: { story: [http.get(api, () => new HttpResponse(null, { status: 404 }))] } },
  },
};
