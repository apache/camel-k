<!--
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
-->

# Camel K plugin for Headlamp

A proof of concept of a [Headlamp](https://headlamp.dev) plugin for Camel K, following the
[design proposal](../proposals/headlamp-plugin.adoc). It is read-only and not released.

It adds a "Camel K" entry to the sidebar with the list of `Integration` resources: phase, `Ready` condition,
runtime, replicas (current / desired) and kit. The detail view of the proposal is not there yet, so a name links to
Headlamp's generic custom resource page.

## Development

Requires Node.js 22 or later.

```shell
npm install
npm run tsc
npm run lint
npm test
npm run build
```

`npm run storybook` starts Storybook with stories for the list. They use sample data and need no cluster.

`npm start` builds the plugin, watches for changes and makes it available to a local Headlamp, which needs a cluster
with the Camel K custom resource definitions installed. In Headlamp Desktop, first enable "Load development plugins"
under Settings > Plugins > Advanced. See the
[Headlamp plugin documentation](https://headlamp.dev/docs/latest/development/plugins/getting-started).

### Windows

The scripts of `@kinvolk/headlamp-plugin` 0.14.0 that wrap other tools fail on Windows with recent Node.js versions.
Run the tools directly instead:

```shell
npx tsc --noEmit
npx eslint -c package.json --max-warnings 0 --ext .js,.ts,.tsx src/
npx vitest run -c node_modules/@kinvolk/headlamp-plugin/config/vite.config.mjs
npx storybook dev -p 6007 -c node_modules/@kinvolk/headlamp-plugin/config/.storybook
```
