package main

// Which of the user's projects a session works in, spec 58.2.

import (
	"path/filepath"

	"deck/internal/model"
)

type projectDir struct{ name, path string } // up to two for one project

// projectDirs returns the folders of the projects: each as typed, with "~/"
// replaced, and also with its links resolved if that names another folder. It
// reads the disk, so it is for a changed configuration and not for each state.
func projectDirs(projects []model.Project, home string) []projectDir {
	var dirs []projectDir
	for _, p := range projects {
		path := expandHome(p.Path, home)
		// Without a full path there is no folder to compare with.
		if !filepath.IsAbs(path) {
			continue
		}
		typed := filepath.Clean(path)
		dirs = append(dirs, projectDir{p.Name, typed})
		if real, err := followLinks(path); err == nil && real != typed {
			dirs = append(dirs, projectDir{p.Name, real})
		}
	}
	return dirs
}

// projectOf returns the name of the project whose folder cwd is or lies in, or
// "" for none. Of several, the one with the longest path wins.
func projectOf(cwd string, dirs []projectDir) string {
	name, longest := "", 0
	for _, d := range dirs {
		if len(d.path) > longest && within(cwd, d.path) {
			name, longest = d.name, len(d.path)
		}
	}
	return name
}
