package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"

	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/utils"
)

// zippedSend holds folder archives built for one send. croc's own ZipFolder
// path writes "<folder>.zip" into the process working directory, which is
// often not writable for a desktop app (C:\Program Files\croc-desktop on
// Windows, / on macOS); the archives are built in a private temp directory.
type zippedSend struct {
	dir     string
	sources map[string]string // archive path -> original folder
}

// zipFoldersForSend replaces each folder in paths with a zip of it. Other
// paths are returned unchanged. The caller must call cleanup.
func zipFoldersForSend(ctx context.Context, paths, exclusions, exactExclusions []string) ([]string, *zippedSend, error) {
	z := &zippedSend{sources: map[string]string{}}
	out := make([]string, 0, len(paths))
	for i, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			z.cleanup()
			return nil, nil, err
		}
		stat, err := os.Lstat(abs)
		if err != nil || !stat.IsDir() {
			out = append(out, p) // croc reports any stat error itself
			continue
		}
		if z.dir == "" {
			if z.dir, err = os.MkdirTemp("", "croc-desktop-zip-"); err != nil {
				return nil, nil, err
			}
		}
		// One subfolder per item: the archive name is the receiver's root
		// folder, so two folders with the same name must keep their names.
		itemDir := filepath.Join(z.dir, strconv.Itoa(i))
		if err = os.Mkdir(itemDir, 0o700); err != nil {
			z.cleanup()
			return nil, nil, err
		}
		dest := filepath.Join(itemDir, zipArchiveName(abs))
		if err = utils.ZipDirectoryWithExactExclusionsContext(ctx, dest, abs, nil, exclusions, exactExclusions); err != nil {
			z.cleanup()
			return nil, nil, err
		}
		z.sources[dest] = abs
		out = append(out, dest)
	}
	return out, z, nil
}

// markArchives flags the folder archives so the receiver extracts them,
// matching croc's ZipFolder behavior.
func (z *zippedSend) markArchives(files []croc.FileInfo) {
	for i := range files {
		if _, ok := z.sources[filepath.Join(files[i].FolderSource, files[i].Name)]; ok {
			files[i].TempFile = true
		}
	}
}

// originalPath maps an archive back to the folder it was made from.
func (z *zippedSend) originalPath(p string) string {
	if src, ok := z.sources[p]; ok {
		return src
	}
	return p
}

func (z *zippedSend) cleanup() {
	if z != nil && z.dir != "" {
		_ = os.RemoveAll(z.dir)
	}
}

// zipArchiveName follows croc: the folder's own name, or "root" for a
// filesystem root such as / or C:\.
func zipArchiveName(abs string) string {
	name := filepath.Base(abs)
	if name == string(os.PathSeparator) || name == "." || filepath.VolumeName(abs)+string(os.PathSeparator) == abs {
		name = "root"
	}
	return name + ".zip"
}
