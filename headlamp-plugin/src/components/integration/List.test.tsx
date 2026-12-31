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

import { lightTheme } from '@kinvolk/headlamp-plugin/lib/components/App/defaultAppThemes';
import { createMuiTheme } from '@kinvolk/headlamp-plugin/lib/lib/themes';
import store from '@kinvolk/headlamp-plugin/lib/redux/stores/store';
import { ThemeProvider } from '@mui/material/styles';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { SnackbarProvider } from 'notistack';
import { Provider } from 'react-redux';
import { MemoryRouter } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { integrations } from './fixtures';
import { IntegrationList } from './List';

// jsdom has no IndexedDB, where Headlamp looks up kubeconfigs before each request.
vi.mock('@kinvolk/headlamp-plugin/lib/stateless/findKubeconfigByClusterName', () => ({
  findKubeconfigByClusterName: async () => null,
}));

const api = '*/apis/camel.apache.org/v1';
const server = setupServer();

beforeAll(() => server.listen({ onUnhandledRequest: 'bypass' }));
beforeEach(() => {
  // Headlamp reads the selected cluster from the URL.
  window.history.pushState({}, '', '/c/test/camel-k/integrations');
  server.use(
    http.get(api, () => HttpResponse.json({ kind: 'APIResourceList' })),
    http.get(`${api}/integrations`, () =>
      HttpResponse.json({
        kind: 'IntegrationList',
        metadata: { resourceVersion: '1' },
        items: integrations,
      })
    )
  );
});
afterEach(() => {
  cleanup();
  server.resetHandlers();
});
afterAll(() => server.close());

function renderList() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <ThemeProvider theme={createMuiTheme(lightTheme)}>
        <Provider store={store}>
          <SnackbarProvider>
            <MemoryRouter>
              <IntegrationList />
            </MemoryRouter>
          </SnackbarProvider>
        </Provider>
      </ThemeProvider>
    </QueryClientProvider>
  );
}

describe('IntegrationList', () => {
  it('shows the columns of the design for each Integration', async () => {
    renderList();

    const row = (await screen.findByText('timer-to-log')).closest('tr')!;
    for (const text of ['default', 'Running', 'True', 'quarkus 3.15.3', '1 / 2', 'kit-d1a2b3c4']) {
      expect(within(row).getByText(text)).toBeTruthy();
    }
    expect(screen.getByText('just-created')).toBeTruthy();
  });

  it('links the name to the generic custom resource page', async () => {
    renderList();

    const link = (await screen.findByText('timer-to-log')).closest('a')!;
    expect(link.getAttribute('href')).toBe(
      '/c/test/customresources/integrations.camel.apache.org/default/timer-to-log'
    );
  });

  it('offers no write action', async () => {
    renderList();

    await screen.findByText('timer-to-log');
    expect(screen.queryByRole('button', { name: /create|edit|delete|row actions/i })).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();
  });

  it('says so when the cluster does not serve the Camel K API', async () => {
    server.use(http.get(api, () => new HttpResponse(null, { status: 404 })));
    renderList();

    expect(await screen.findByText(/Camel K was not detected/)).toBeTruthy();
  });

  it('does not claim Camel K is missing when the user may not read it', async () => {
    server.use(http.get(api, () => new HttpResponse(null, { status: 403 })));
    renderList();

    expect(await screen.findByText('timer-to-log')).toBeTruthy();
  });
});
