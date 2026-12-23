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

package registry

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/apache/camel-k/v2/pkg/util/io"

	"github.com/apache/camel-k/v2/pkg/client"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"
)

const RegistrySecretConfEnvVar = "REGISTRY_SECRET_CONF"
const RegistryDockerConfFilename = ".dockerconfigjson"
const jibConfigExtension = "config.json"

// MountSecretRegistryConfig write a file containing the secret registry config in a temporary folder.
// The procedure tries to read the secret from "REGISTRY_SECRET_CONF" environment variable, as, such a value
// could have been provided by operator in "Pod" build strategy.
func MountSecretRegistryConfig(ctx context.Context, c client.Client, namespace, prefix, name string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}

	if os.Getenv(RegistrySecretConfEnvVar) != "" {
		return mountSecretRegistryConfigFromEnvVar(dir)
	}

	// TODO: this part is likely to be removed when dropping the support of "routine" build strategy.
	var secret corev1.Secret
	if err := c.Get(ctx, ctrl.ObjectKey{Namespace: namespace, Name: name}, &secret); err != nil {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			err = errors.Join(err, removeErr)
		}

		return "", err
	}

	for file, content := range secret.Data {
		if err := os.WriteFile(filepath.Join(dir, remap(file)), content, io.FilePerm600); err != nil {
			if removeErr := os.RemoveAll(dir); removeErr != nil {
				err = errors.Join(err, removeErr)
			}

			return "", err
		}
	}

	return dir, nil
}

// Use any secret mounted as an env var.
func mountSecretRegistryConfigFromEnvVar(dir string) (string, error) {
	registrySecretValue := os.Getenv(RegistrySecretConfEnvVar)
	// #nosec G703 -- jibConfigExtension is a fixed filename; dir is a trusted directory.
	if err := os.WriteFile(filepath.Join(dir, jibConfigExtension), []byte(registrySecretValue), io.FilePerm600); err != nil {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			err = errors.Join(err, removeErr)
		}

		return "", err
	}

	return dir, nil
}

func remap(name string) string {
	if name == RegistryDockerConfFilename {
		return jibConfigExtension
	}

	return name
}
