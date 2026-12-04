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

package io

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSanitizePath(t *testing.T) {
	baseDir := filepath.Join("tmp", "project")

	tests := []struct {
		name        string
		subPath     string
		expected    string
		expectError bool
	}{
		{
			name:        "simple relative path",
			subPath:     "foo.java",
			expected:    filepath.Join(baseDir, "foo.java"),
			expectError: false,
		},
		{
			name:        "nested relative path",
			subPath:     filepath.Join("sub", "dir", "Route.java"),
			expected:    filepath.Join(baseDir, "sub", "dir", "Route.java"),
			expectError: false,
		},
		{
			name:        "relative path with inner dots",
			subPath:     filepath.Join("sub", "..", "Route.java"),
			expected:    filepath.Join(baseDir, "Route.java"),
			expectError: false,
		},
		{
			name:        "absolute-like path treated as relative",
			subPath:     "/etc/passwd",
			expected:    filepath.Join(baseDir, "etc", "passwd"),
			expectError: false,
		},
		{
			name:        "path traversal escaping base dir",
			subPath:     "../escape.txt",
			expectError: true,
		},
		{
			name:        "deep path traversal escaping base dir",
			subPath:     filepath.Join("..", "..", "etc", "passwd"),
			expectError: true,
		},
		{
			name:        "current dir dot",
			subPath:     ".",
			expected:    baseDir,
			expectError: false,
		},
		{
			name:        "empty string",
			subPath:     "",
			expected:    baseDir,
			expectError: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := SanitizePath(baseDir, tc.subPath)
			if tc.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.expected, result)
			}
		})
	}
}
