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

import { StatusLabel, StatusLabelProps } from '@kinvolk/headlamp-plugin/lib/components/common';

const inProgressPhases = [
  'Waiting For Platform',
  'Initialization',
  'Building Kit',
  'Build Submitted',
  'Build Running',
  'Deploying',
  'Undeploying',
];

/** Phases this plugin does not know get no colour, so a newer operator does not break the view. */
export function phaseStatus(phase: string): StatusLabelProps['status'] {
  if (phase === 'Running') {
    return 'success';
  }
  if (phase === 'Error') {
    return 'error';
  }
  return inProgressPhases.includes(phase) ? 'warning' : '';
}

export function PhaseLabel({ phase }: { phase: string }) {
  return phase ? <StatusLabel status={phaseStatus(phase)}>{phase}</StatusLabel> : <>-</>;
}
