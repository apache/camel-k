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

import { describe, expect, it } from 'vitest';
import { integrations } from '../components/integration/fixtures';
import { Integration } from './integration';

function byName(name: string) {
  return new Integration(integrations.find(it => it.metadata.name === name)!);
}

describe('Integration', () => {
  it('reads the list columns from the status', () => {
    const it = byName('timer-to-log');

    expect(it.phase).toBe('Running');
    expect(it.ready).toBe('True');
    expect(it.runtime).toBe('quarkus 3.15.3');
    expect(it.replicas).toBe('1 / 2');
    expect(it.kitName).toBe('kit-d1a2b3c4');
  });

  it('picks the Ready condition among others', () => {
    expect(byName('broken-route').ready).toBe('False');
  });

  it('copes with a resource the operator has not reconciled yet', () => {
    const it = byName('just-created');

    expect(it.phase).toBe('');
    expect(it.ready).toBe('');
    expect(it.runtime).toBe('');
    expect(it.replicas).toBe('- / 1');
    expect(it.kitName).toBe('');
  });
});
