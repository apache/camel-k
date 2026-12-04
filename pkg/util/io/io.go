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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	FilePerm600 os.FileMode = 0o600 // For secret files.
	FilePerm644 os.FileMode = 0o644 // For normal files.
	FilePerm755 os.FileMode = 0o755 // For directory or execute files.
	FilePerm700 os.FileMode = 0o700 // For directory
	FilePerm400 os.FileMode = 0o400 // For read only files
)

// SanitizePath joins baseDir and subPath ensuring that the resulting path is within baseDir.
// It returns an error if subPath attempts to escape baseDir (e.g. through directory traversal).
func SanitizePath(baseDir, subPath string) (string, error) {
	cleanBase := filepath.Clean(baseDir)
	cleanSub := filepath.Clean(subPath)
	if filepath.IsAbs(cleanSub) {
		cleanSub = strings.TrimPrefix(cleanSub, string(filepath.Separator))
	}
	target := filepath.Join(cleanBase, cleanSub)
	rel, err := filepath.Rel(cleanBase, target)
	if err != nil {
		return "", fmt.Errorf("invalid path %q: %w", subPath, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes base directory", subPath)
	}

	return target, nil
}

// CopyDir programmatically "cp -r src dst".
func CopyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)

		if d.IsDir() {
			return os.MkdirAll(target, FilePerm755)
		}

		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)

	return err
}
