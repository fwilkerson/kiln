package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// build fills a folder with the files of a release, from a checkout of its tag. It fails where Go stamps kiln with
// another version, as it does where the checkout holds a change or lacks the tag.
func build(ctx context.Context, checkout, version, folder string) error {
	temp, err := os.MkdirTemp("", "kiln-build-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(temp)

	var sums bytes.Buffer

	for _, arch := range []string{"amd64", "arm64"} {
		program := filepath.Join(temp, arch)
		if _, err := command(ctx, checkout, []string{"CGO_ENABLED=0", "GOOS=darwin", "GOARCH=" + arch},
			"go", "build", "-trimpath", "-buildvcs=true", "-ldflags=-s -w", "-o", program, "./cmd/kiln"); err != nil {
			return err
		}

		if info, err := buildinfo.ReadFile(program); err != nil {
			return err
		} else if info.Main.Version != version {
			return fmt.Errorf("this checkout builds kiln %s, and not %s. Build in a clean checkout of that tag",
				info.Main.Version, version)
		}

		name := "kiln_darwin_" + arch

		packed, err := pack(name, program, filepath.Join(checkout, "LICENSE"), filepath.Join(checkout, "README.md"))
		if err != nil {
			return err
		}

		name += ".tar.gz"
		if err := os.WriteFile(filepath.Join(folder, name), packed, 0o644); err != nil {
			return err
		}

		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(packed), name)
	}

	return os.WriteFile(filepath.Join(folder, checksums), sums.Bytes(), 0o644)
}

// pack returns an archive of one folder, with kiln and some documents. The tar of macOS would add its own attributes of
// each file, and the name of whoever builds.
func pack(folder, program string, documents ...string) ([]byte, error) {
	var packed bytes.Buffer

	zipped := gzip.NewWriter(&packed)
	archive := tar.NewWriter(zipped)

	add := func(name, from string, mode int64) error {
		text, err := os.ReadFile(from)
		if err != nil {
			return err
		}

		if err := archive.WriteHeader(&tar.Header{Name: folder + "/" + name, Mode: mode, Size: int64(len(text)),
			ModTime: time.Now()}); err != nil {
			return err
		}

		_, err = archive.Write(text)

		return err
	}

	if err := add("kiln", program, 0o755); err != nil {
		return nil, err
	}

	for _, d := range documents {
		if err := add(filepath.Base(d), d, 0o644); err != nil {
			return nil, err
		}
	}

	if err := archive.Close(); err != nil {
		return nil, err
	}

	if err := zipped.Close(); err != nil {
		return nil, err
	}

	return packed.Bytes(), nil
}
