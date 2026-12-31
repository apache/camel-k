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

import { K8s, useTranslation } from '@kinvolk/headlamp-plugin/lib';
import { EmptyContent, Loader } from '@kinvolk/headlamp-plugin/lib/components/common';
import { PropsWithChildren, useEffect, useState } from 'react';
import { isCamelKInstalled } from '../../isCamelKInstalled';

/** Renders its children when at least one of the selected clusters serves the Camel K API. */
export function CamelKInstallCheck({ children }: PropsWithChildren<{}>) {
  const { t } = useTranslation();
  const selectedClusters = K8s.useSelectedClusters();
  const clusterKey = selectedClusters.join('+');
  const [installed, setInstalled] = useState<boolean | null>(null);

  useEffect(() => {
    let current = true;
    setInstalled(null);
    const clusters = selectedClusters.length > 0 ? selectedClusters : [''];
    Promise.all(clusters.map(isCamelKInstalled)).then(results => {
      if (current) {
        setInstalled(results.some(Boolean));
      }
    });
    return () => {
      current = false;
    };
  }, [clusterKey]);

  if (installed === null) {
    return <Loader title={t('Checking whether Camel K is installed')} />;
  }
  if (!installed) {
    return <EmptyContent>{t('Camel K was not detected on this cluster.')}</EmptyContent>;
  }
  return <>{children}</>;
}
