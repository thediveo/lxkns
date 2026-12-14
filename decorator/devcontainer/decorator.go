// Copyright 2026 Harald Albrecht.
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not
// use this file except in compliance with the License. You may obtain a copy
// of the License at
//
//    http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS, WITHOUT
// WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the
// License for the specific language governing permissions and limitations
// under the License.

package devcontainer

import (
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/thediveo/go-plugger/v3"

	"github.com/thediveo/lxkns/decorator"
	"github.com/thediveo/lxkns/model"
)

const (
	CodespaceNameLabelName    = "lxkns.codespace.name"
	DevContainerNameLabelName = "lxkns.devcontainer.name"
)

const (
	DevcontainerConfigfileLabelName  = "devcontainer.config_file"
	DevcontainerLocalfolderLabelName = "devcontainer.local_folder"
	DevcontainerMetadataLabelName    = "devcontainer.metadata"
)

// Metadata for a devcontainer (including codespace) consists of a sequence of
// configuration blocks.
type Metadata []ConfigBlock

// ConfigBlock is our limited view on a configuration block, where we are solely
// interested in the presence of a “containerEnv” field that hopefully
// contains an object with “magic” environment variable fields.
type ConfigBlock struct {
	ContainerEnv CodespaceContainerEnv `json:"containerEnv"`
}

// CodespaceContainerEnv is our specialized view on a container environment
// definition with “magic” env variables that tell us more about a codespace.
type CodespaceContainerEnv struct {
	Codespaces     string `json:"CODESPACES"`     // "true"; yes, it's a string, not a because it's an env var.
	RepositoryName string `json:"RepositoryName"` // actually the codespace name, eh?!
}

// Register this Decorator plugin.
func init() {
	plugger.Group[decorator.Decorate]().Register(
		Decorate, plugger.WithPlugin("devcontainer"))
}

// Decorate all devcontainers, differentiating between “standalone”
// devcontainers and devcontainers in codespaces.
func Decorate(engines []*model.ContainerEngine, _ map[string]string) {
	total := 0
	for _, engine := range engines {
		for _, cntr := range engine.Containers {
			switch {
			case detectLocalDevContainer(cntr):
				// nothing more to do
			case detectCodespace(cntr):
				// nothing more to do
			}
		}
	}
	if total > 0 {
		slog.Info("discovered devcontainers", slog.Int("count", total))
	}
}

// detectLocalDevContainer adds a devcontainer name label in case of a "local"
// devcontainer that has a seemingly absolute local folder path label attached
// and returns true, otherwise false.
//
// One pitfall is that using a devcontainer on WSL2 on a Windows host causes
// the "devcontainer.local_folder" label to contain a seemingly absolute path
// akin to "\\wsl.localhost\<distro>\<path>\project", yikes. However, there is
// nothing in the devcontainer specification that guarantees the devcontainer
// folder path is absolute.
//
// Since this code runs on Linux, filepath.Base cannot handle Windows path
// separators. We therefore recognize Windows paths by their syntax:
//   - Drive-absolute paths (e.g. C:\foo or C:/foo).
//   - UNC paths (e.g. \\server\share\foo).
//   - Relative paths containing backslashes (e.g. foo\bar).
//
// Relative paths containing only forward slashes are unambiguous, as both
// POSIX and Windows use '/' as a path separator.
//
// Relative paths containing backslashes are inherently ambiguous: they could
// either be Windows paths or POSIX paths containing backslashes in their
// filenames. We assume they are Windows paths.
//
// Windows device paths and drive-relative paths (e.g. C:foo) are not
// explicitly supported.
func detectLocalDevContainer(cntr *model.Container) bool {
	// Without a local folder path, there is no name to derive.
	localFolderPath := cntr.Labels[DevcontainerLocalfolderLabelName]
	if localFolderPath == "" {
		return false
	}
	// filepath.Base follows the OS on which this code runs (Linux), so it does
	// not recognize Windows backslashes as path separators. Thus, we detect
	// Windows paths explicitly so we can handle their separators below.
	isWindowsPath := strings.HasPrefix(localFolderPath, `\\`) ||
		(len(localFolderPath) >= 3 &&
			isDriveLetter(localFolderPath[0]) &&
			localFolderPath[1] == ':' &&
			(localFolderPath[2] == '/' || localFolderPath[2] == '\\')) ||
		strings.Contains(localFolderPath, `\`)
	// Use the native path handling for POSIX paths. For Windows paths, trim
	// trailing separators and extract the final component using both
	// possible Windows path separators.
	name := filepath.Base(localFolderPath)
	if isWindowsPath {
		p := strings.TrimRight(localFolderPath, `/\`)
		// A Windows drive root (e.g. C:\) has no directory name.
		if len(p) == 2 && p[1] == ':' {
			return false
		}
		name = p[strings.LastIndexAny(p, `/\`)+1:]
	}
	// Reject paths that do not yield a meaningful directory name.
	if name == "" || name == "/" || name == "." {
		return false
	}
	// Store the extracted directory name as the devcontainer name.
	cntr.Labels[DevContainerNameLabelName] = name
	return true
}

// isDriveLetter returns true if the ASCII char c is a WinDOS drive letter,
// regardless of case.
func isDriveLetter(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// detectCodespace adds a codespace name label if the specified container has to
// correct metadata label attached and returns true, otherwise false.
func detectCodespace(cntr *model.Container) bool {
	metadataLabel := cntr.Labels[DevcontainerMetadataLabelName]
	if metadataLabel == "" {
		return false
	}
	var metadata Metadata
	if err := json.Unmarshal([]byte(metadataLabel), &metadata); err != nil {
		return false
	}
	for _, block := range metadata {
		if block.ContainerEnv.Codespaces != "true" {
			continue
		}
		codespaceName := block.ContainerEnv.RepositoryName
		if codespaceName == "" {
			continue
		}
		cntr.Labels[CodespaceNameLabelName] = codespaceName
	}
	return true
}
