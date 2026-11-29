package main

import (
	"io/fs"
	"path"
)

type noDirFS struct {
	fsys fs.FS
}

func (n noDirFS) Open(name string) (fs.File, error) {
	f, err := n.fsys.Open(name)
	if err != nil {
		return nil, err
	}

	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}

	if info.IsDir() {
		// allow the directory only if it has an index.html
		index, err := n.fsys.Open(path.Join(name, "index.html"))
		if err != nil {
			f.Close()
			return nil, fs.ErrNotExist // becomes a 404
		}
		index.Close()
	}

	return f, nil
}
