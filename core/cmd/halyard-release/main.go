// Command halyard-release signs release artifacts and writes the update
// manifest that the desktop app and `halyard update` read (core/pkg/update).
// Maintainers run it; it is not shipped to users.
//
//	halyard-release keygen -out release.key        # prints the public key to pin
//	halyard-release manifest -key release.key -product halyard -version 1.2.0 -channel stable \
//	    [-url-prefix https://host/v1.2.0/] -out stable/latest.json linux/amd64=dist/halyard_linux_amd64 ...
//	halyard-release prepare [-bump auto|patch|minor|major] [-beta] [-version X.Y.Z] [-changelog CHANGELOG.md]
//
// prepare picks the next version from the Unreleased entries (or takes
// -version), renames Unreleased to it with today's date, and prints it.
//
// The private key comes from -key, or from HALYARD_RELEASE_KEY (its PEM
// text, for CI secrets). It is never printed.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/changelog"
	"github.com/AnoRebel/halyard/core/pkg/update"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "halyard-release:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: halyard-release keygen|manifest|prepare [flags]")
	}
	switch args[0] {
	case "keygen":
		return keygen(args[1:], stdout)
	case "manifest":
		return manifest(args[1:])
	case "prepare":
		return prepare(args[1:], stdout)
	}
	return fmt.Errorf("unknown command %q (keygen, manifest or prepare)", args[0])
}

func prepare(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("prepare", flag.ContinueOnError)
	bump := fs.String("bump", "auto", "auto, patch, minor or major")
	beta := fs.Bool("beta", false, "make it the next -beta.N of that version")
	version := fs.String("version", "", "use this version instead of working one out")
	path := fs.String("changelog", "CHANGELOG.md", "the changelog to update")
	date := fs.String("date", time.Now().UTC().Format("2006-01-02"), "release date")
	if err := fs.Parse(args); err != nil {
		return err
	}
	src, err := os.ReadFile(*path)
	if err != nil {
		return err
	}
	c, err := changelog.Parse(string(src))
	if err != nil {
		return err
	}
	next, err := c.Next(*bump, *beta)
	if err != nil {
		return err
	}
	if *version != "" {
		next = strings.TrimPrefix(*version, "v")
		for _, v := range c.Versions {
			if v.Version != "Unreleased" && changelog.Compare(next, v.Version) <= 0 {
				return fmt.Errorf("version %s is not newer than %s", next, v.Version)
			}
		}
	}
	out, err := changelog.Release(string(src), next, *date)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*path, []byte(out), 0o644); err != nil {
		return err
	}
	fmt.Fprintln(stdout, next)
	return nil
}

func keygen(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	out := fs.String("out", "", "file for the private key (created, owner-only; never overwritten)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("keygen: -out is required")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, base64.StdEncoding.EncodeToString(pub))
	return nil
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	var b []byte
	var err error
	if path != "" {
		b, err = os.ReadFile(path)
	} else if env := os.Getenv("HALYARD_RELEASE_KEY"); env != "" {
		b = []byte(env)
	} else {
		return nil, errors.New("no signing key: pass -key FILE or set HALYARD_RELEASE_KEY")
	}
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, errors.New("the signing key is not PEM")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, errors.New("the signing key is not a PKCS #8 private key")
	}
	ed, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("the signing key is not Ed25519")
	}
	return ed, nil
}

func manifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ContinueOnError)
	keyPath := fs.String("key", "", "private key file (default: $HALYARD_RELEASE_KEY)")
	version := fs.String("version", "", "release version, e.g. 1.2.0")
	channel := fs.String("channel", "stable", "release channel: stable or beta")
	product := fs.String("product", "", "the app these files are: halyard (command line) or halyard-desktop (desktop and Android)")
	name := fs.String("name", "", "release name (optional)")
	notes := fs.String("notes", "", "file with release notes (optional)")
	out := fs.String("out", "", "manifest file to write, e.g. stable/latest.json")
	critical := fs.Bool("critical", false, "mark the release critical (servers warn their admins)")
	changes := fs.String("changelog", "", "the release's changelog.json, signed and named in the manifest (publish it beside it)")
	prefix := fs.String("url-prefix", "", "URL the files are published under, when not beside the manifest (e.g. https://host/releases/download/v1.2.0/)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version == "" || *out == "" || fs.NArg() == 0 {
		return errors.New("manifest: -version, -out and at least one artifact (GOOS/GOARCH=path) are required")
	}
	if *channel != "stable" && *channel != "beta" {
		return fmt.Errorf("manifest: channel %q is not stable or beta", *channel)
	}
	if *product != update.CLI && *product != update.Desktop {
		return fmt.Errorf("manifest: -product %q is not %s or %s", *product, update.CLI, update.Desktop)
	}
	key, err := loadKey(*keyPath)
	if err != nil {
		return err
	}
	m := update.Manifest{SchemaVersion: update.SchemaVersion, Version: *version, Channel: *channel,
		Name: *name, PublishedAt: time.Now().UTC().Format(time.RFC3339)}
	m.Metadata = map[string]any{}
	if *critical {
		m.Metadata["critical"] = true
	}
	if *changes != "" {
		a, err := artifact(key, *changes)
		if err != nil {
			return err
		}
		a.Platform, a.Arch = "", ""
		a.URL = *prefix + a.URL
		m.Metadata["changelog"] = a
	}
	if *notes != "" {
		b, err := os.ReadFile(*notes)
		if err != nil {
			return err
		}
		m.Notes = string(b)
	}
	for _, arg := range fs.Args() {
		a, err := artifact(key, arg)
		if err != nil {
			return err
		}
		a.URL = *prefix + a.URL
		m.Artifacts = append(m.Artifacts, a)
	}
	if err := m.SignRelease(key, *product); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(*out, append(b, '\n'), 0o644)
}

// artifact signs one "GOOS/GOARCH=path" (or the changelog, a bare path). Its URL
// is the file name, relative to the manifest: publish the files beside it.
func artifact(key ed25519.PrivateKey, arg string) (update.Artifact, error) {
	target, path, ok := strings.Cut(arg, "=")
	if !ok {
		target, path = "", arg
	}
	f, err := os.Open(path)
	if err != nil {
		return update.Artifact{}, err
	}
	defer f.Close()
	a, err := update.Sign(key, f)
	if err != nil {
		return update.Artifact{}, err
	}
	a.Filename = filepath.Base(path)
	a.URL = a.Filename
	if target != "" {
		goos, goarch, ok := strings.Cut(target, "/")
		if !ok || goos == "" || goarch == "" {
			return update.Artifact{}, fmt.Errorf("artifact %q: want GOOS/GOARCH=path", arg)
		}
		a.Platform, a.Arch = goos, goarch
	}
	return a, nil
}
