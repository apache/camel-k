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

package trait

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	v1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1"
	traitv1 "github.com/apache/camel-k/v2/pkg/apis/camel/v1/trait"
	util "github.com/apache/camel-k/v2/pkg/util/gitops"
	"github.com/apache/camel-k/v2/pkg/util/io"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime/pkg/client"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
)

const (
	gitOpsTraitID    = "gitops"
	gitOpsTraitOrder = 1700
)

type gitOpsTrait struct {
	BaseTrait
	traitv1.GitOpsTrait `property:",squash"`
}

func newGitOpsTrait() Trait {
	return &gitOpsTrait{
		BaseTrait: NewBaseTrait(gitOpsTraitID, gitOpsTraitOrder),
	}
}

func (t *gitOpsTrait) Configure(e *Environment) (bool, *TraitCondition, error) {
	if e.Integration == nil || !ptr.Deref(t.Enabled, false) {
		return false, nil, nil
	}

	return e.IntegrationInPhase(v1.IntegrationPhaseBuildComplete), nil, nil
}

func (t *gitOpsTrait) Apply(e *Environment) error {
	// Register a post action that is in charge to create a PR on the Git project.
	// It must be done on Deploying phase in order to catch the Integration status changed
	// after all traits executed in that phase.
	e.PostActions = append(e.PostActions, func(env *Environment) error {
		gitToken, err := util.GitToken(env.Ctx, env.Client, env.Integration.Namespace, t.Secret)
		if err != nil {
			return err
		}
		if gitToken == "" {
			return errors.New("no git token provided")
		}

		return t.pushGitOpsRepo(env.Ctx, env.Integration, gitToken)
	})

	return nil
}

// withTempDir wraps the execution of a function making sure to create a temporary directory and cleaning it when finishing
// the function.
func withTempDir(fn func(dir string) error) error {
	dir, err := os.MkdirTemp("tmp", "integration-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	return fn(dir)
}

// pushGitOpsRepo makes sure to use a temporary directory.
func (t *gitOpsTrait) pushGitOpsRepo(ctx context.Context, it *v1.Integration, token string) error {
	return withTempDir(func(dir string) error {
		return t.pushGitOpsItInGitRepo(ctx, it, dir, token)
	})
}

// pushGitOpsItInGitRepo is in charge to clone the repo, do the kustomize overlays and push the changes
// to a new branch.
func (t *gitOpsTrait) pushGitOpsItInGitRepo(ctx context.Context, it *v1.Integration, dir, token string) error {
	gitConf := t.gitConf(it)

	pipe, err := t.findOwnerPipe(ctx, it)
	if err != nil {
		return err
	} else if pipe != nil && gitConf.URL == "" {
		// Pipes have no .spec.git fallback, so the URL must be provided via the trait
		return errors.New("gitops trait requires a git URL when used with a Pipe")
	}

	// Clone repo
	repo, err := util.CloneGitProject(gitConf, dir, t.getUsername(), token)
	if err != nil {
		return err
	}
	w, err := repo.Worktree()
	if err != nil {
		return err
	}

	// Create a new branch
	nowDate := time.Now().Format("20060102-150405")
	branchName := t.BranchPush
	if branchName == "" {
		branchName, err = getBranchName(&it.Status)
		if err != nil {
			return err
		}
	}
	commitMessage := "feat(ci): build completed on " + nowDate
	branchRef := plumbing.NewBranchReferenceName(branchName)

	err = w.Checkout(&git.CheckoutOptions{
		Branch: branchRef,
		Create: true,
	})
	if err != nil {
		return err
	}

	// Generate Kustomize content (it may override upstream content)
	ciCdDir, err := io.SanitizePath(dir, t.getIntegrationsDirectory())
	if err != nil {
		return err
	}
	err = os.MkdirAll(ciCdDir, io.FilePerm755)
	if err != nil {
		return err
	}

	kit, err := getIntegrationKit(ctx, t.Client, it)
	if err != nil {
		return err
	}

	if pipe != nil {
		for _, overlay := range t.getOverlays() {
			destPipe := util.EditPipe(pipe, it, kit, overlay, "")
			err = util.AppendKustomizePipe(destPipe, ciCdDir, t.getOverwriteOverlay())
			if err != nil {
				return err
			}
		}
	} else {
		for _, overlay := range t.getOverlays() {
			destIntegration := util.EditIntegration(it, kit, overlay, "")
			err = util.AppendKustomizeIntegration(destIntegration, ciCdDir, t.getOverwriteOverlay())
			if err != nil {
				return err
			}
		}
	}

	// Commit and push new content
	relCiCdDir, err := filepath.Rel(dir, ciCdDir)
	if err != nil {
		return err
	}
	_, err = w.Add(relCiCdDir)
	if err != nil {
		return err
	}
	_, err = w.Commit(commitMessage, &git.CommitOptions{
		Author: &object.Signature{
			Name:  t.getCommitterName(),
			Email: t.getCommitterEmail(),
			When:  time.Now(),
		},
	})
	if err != nil {
		return err
	}

	gitPushOptions := &git.PushOptions{
		RemoteURL: gitConf.URL,
		Auth: &http.BasicAuth{
			Username: t.getUsername(),
			Password: token,
		},
		RefSpecs: []config.RefSpec{
			config.RefSpec(branchRef + ":" + branchRef),
		},
		// Note: this is needed to make the task idempotent without returning any error.
		// Even if more parallel reconciliations are kicked off, we always push the same content,
		// possibly more than once, without risking to raise an error.
		Force: true,
	}

	err = repo.Push(gitPushOptions)
	if err != nil {
		return err
	}

	// Publish a condition to notify the change was pushed to the branch
	resourceKind := v1.IntegrationKind
	if pipe != nil {
		resourceKind = v1.PipeKind
	}
	it.Status.SetCondition(
		v1.IntegrationConditionType("GitPushed"),
		corev1.ConditionTrue,
		"PushedToGit",
		fmt.Sprintf("%s changes pushed to branch %s", resourceKind, branchName),
	)

	return nil
}

// findOwnerPipe checks if the Integration was created by a Pipe and returns it.
func (t *gitOpsTrait) findOwnerPipe(ctx context.Context, it *v1.Integration) (*v1.Pipe, error) {
	for _, o := range it.OwnerReferences {
		if o.Kind == v1.PipeKind && strings.HasPrefix(o.APIVersion, v1.SchemeGroupVersion.Group) {
			pipe := &v1.Pipe{}
			key := ctrl.ObjectKey{Namespace: it.Namespace, Name: o.Name}
			if err := t.Client.Get(ctx, key, pipe); err != nil {
				return nil, fmt.Errorf("could not load Pipe %q: %w", o.Name, err)
			}

			return pipe, nil
		}
	}

	return nil, nil //nolint:nilnil
}

// gitConf returns the git repo configuration where to pull the project from. If no value is provided, then, it takes
// the value coming from Integration git project (if specified).
func (t *gitOpsTrait) gitConf(it *v1.Integration) v1.GitConfigSpec {
	gitConf := v1.GitConfigSpec{
		URL:    t.URL,
		Branch: t.Branch,
		Tag:    t.Tag,
		Commit: t.Commit,
	}
	if it.Spec.Git != nil {
		if gitConf.URL == "" {
			gitConf.URL = it.Spec.Git.URL
		}
		if gitConf.Branch == "" {
			gitConf.Branch = it.Spec.Git.Branch
		}
		if gitConf.Tag == "" {
			gitConf.Tag = it.Spec.Git.Tag
		}
		if gitConf.Commit == "" {
			gitConf.Commit = it.Spec.Git.Commit
		}
	}

	return gitConf
}

// Return the trait overlays or a default value.
func (t *gitOpsTrait) getOverlays() []string {
	if t.Overlays == nil {
		return []string{"dev", "stag", "prod"}
	}

	return t.Overlays
}

// Return the trait overwrite overlay parameter or a default value.
func (t *gitOpsTrait) getOverwriteOverlay() bool {
	return t.OverwriteOverlay
}

// Return the trait Integrations directory parameter or a default value.
func (t *gitOpsTrait) getIntegrationsDirectory() string {
	if t.IntegrationDirectory == "" {
		return "integrations"
	}

	return t.IntegrationDirectory
}

// Return the trait username parameter or a default value.
func (t *gitOpsTrait) getUsername() string {
	if t.Username == "" {
		return util.DefaultGitUsername
	}

	return t.Username
}

// Return the trait committer name parameter or a default value.
func (t *gitOpsTrait) getCommitterName() string {
	if t.CommiterName == "" {
		return "Camel K Operator"
	}

	return t.CommiterName
}

// Return the trait committer email parameter or a default value.
func (t *gitOpsTrait) getCommitterEmail() string {
	if t.CommiterEmail == "" {
		return "camel-k-operator@apache.org"
	}

	return t.CommiterEmail
}

// getBranchName returns the branch name to use based on the timestamp.
func getBranchName(status *v1.IntegrationStatus) (string, error) {
	if status.BuildTimestamp == nil {
		return "", errors.New("no Build timestamp available in Integration status")
	}
	// NOTE: this is important to guarantee idempotency. We make sure not to create
	// more than one branch from different reconciliation cycles.
	branchNameDate := status.BuildTimestamp.Format("20060102-150405")

	return "cicd/candidate-release-" + branchNameDate, nil
}
