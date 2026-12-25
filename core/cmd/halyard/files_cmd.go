package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

const passwordEnv = "HALYARD_ZIP_PASSWORD"

// checkPatterns refuses patterns path.Match can't read.
func checkPatterns(patterns []string) error {
	for _, p := range patterns {
		if _, err := path.Match(p, ""); err != nil || p == "" {
			return usagef("%q is not a pattern (use * and ?, like '*.pdf')", p)
		}
	}
	return nil
}

// matches reports whether a pattern matches name or a folder it is in. It
// may start at any folder: "photos/*.jpg" matches "trip/photos/a.jpg".
func matches(patterns []string, name string) bool {
	parts := strings.Split(name, "/")
	for _, p := range patterns {
		p = strings.Trim(p, "/")
		n := strings.Count(p, "/") + 1
		for i := 0; i+n <= len(parts); i++ {
			if ok, _ := path.Match(p, strings.Join(parts[i:i+n], "/")); ok {
				return true
			}
		}
	}
	return false
}

// pick chooses the files the patterns match, in ZIP files too: those match
// as a path below the ZIP file's own, as in "photos.zip/*.jpg". list returns
// a ZIP file's contents. Files saved before are left out.
func pick(files []engine.SessionFile, patterns []string, list func(file int) ([]zipview.Entry, error), password func() (string, error)) (c transfer.Choice, err error) {
	c.Files = []int{}
	for _, f := range files {
		switch {
		case f.Saved:
		case matches(patterns, f.Path):
			c.Files = append(c.Files, f.Index)
		case f.Zip:
			es, err := list(f.Index)
			if errors.Is(err, zipview.ErrDamaged) || errors.Is(err, zipview.ErrTooLarge) {
				continue // to be taken whole or not at all
			}
			if err != nil {
				return c, err
			}
			z := transfer.ZipChoice{File: f.Index}
			for _, e := range es {
				if e.Refused != "" || e.Saved || !matches(patterns, f.Path+"/"+e.Path) {
					continue
				}
				z.Entries = append(z.Entries, e.Index)
				if e.Locked && z.Password == "" {
					if z.Password, err = password(); err != nil {
						return c, err
					}
				}
			}
			if len(z.Entries) > 0 {
				c.Zips = append(c.Zips, z)
			}
		}
	}
	if len(c.Files) == 0 && len(c.Zips) == 0 {
		return c, fmt.Errorf("no file matches %s", strings.Join(patterns, ", "))
	}
	return c, nil
}

// parseRenames reads --rename OLD=NEW flags.
func parseRenames(flags []string) (manifest.Names, error) {
	n := manifest.Names{}
	for _, f := range flags {
		i := strings.LastIndex(f, "=")
		if i <= 0 || i == len(f)-1 {
			return nil, usagef("--rename takes OLD=NEW, like 'trip/IMG_1.jpg=beach.jpg', not %q", f)
		}
		n[strings.Trim(f[:i], "/")] = f[i+1:]
	}
	return n, n.Check(nil)
}

// sendNames makes paths absolute and says under which name to send the ones
// that names has, as given or by their own name.
func sendNames(paths []string, names manifest.Names) (map[string]string, error) {
	out, used := map[string]string{}, 0
	for i, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		for _, old := range []string{filepath.Base(abs), strings.Trim(p, "/")} {
			if to, ok := names[old]; ok {
				out[abs] = to
			}
		}
		if out[abs] != "" {
			used++
		}
		paths[i] = abs
	}
	if used < len(names) {
		return nil, usagef("--rename: OLD has to be one of the files or folders you send")
	}
	return out, nil
}

// renames turns the names asked for into ones for this transfer: without a
// folder, OLD is any file or folder called that.
func renames(files []engine.SessionFile, asked manifest.Names) manifest.Names {
	out := manifest.Names{}
	for old, to := range asked {
		out[old] = to
		for _, f := range files {
			for p := f.Path; p != "." && !strings.Contains(old, "/"); p = path.Dir(p) {
				if path.Base(p) == old {
					out[p] = to
				}
			}
		}
	}
	return out
}

// zipPassword asks once for the password of protected ZIP files, or takes
// it from the environment: on the command line others could see it.
func zipPassword(a *app) func() (string, error) {
	var p string
	return func() (string, error) {
		if p != "" {
			return p, nil
		}
		if p = os.Getenv(passwordEnv); p != "" {
			return p, nil
		}
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return "", fmt.Errorf("the ZIP file is password protected: set %s", passwordEnv)
		}
		fmt.Fprint(a.stderr, "Password for the ZIP file: ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(a.stderr)
		p = string(b)
		return p, err
	}
}

// chooseOnly is ReceiveOptions.Choose for recv --only and --rename.
func chooseOnly(a *app, patterns []string, names manifest.Names) func(*manifest.Manifest, transfer.Inside) (transfer.Choice, error) {
	password := zipPassword(a)
	return func(m *manifest.Manifest, in transfer.Inside) (transfer.Choice, error) {
		if m.Text != nil {
			return transfer.Choice{}, nil
		}
		c, err := pick(engine.FilesOf(m), patterns, in.List, password)
		if len(names) > 0 {
			c.Names = renames(engine.FilesOf(m), names)
			err = errors.Join(err, c.Names.Check(m.Files))
		}
		for _, z := range c.Zips {
			if err == nil {
				err = in.CheckPassword(z)
			}
		}
		if err != nil {
			a.progress("Declined: %v\n", err)
		}
		return c, err
	}
}

func newFiles(a *app) *cobra.Command {
	var get, rename []string
	c := &cobra.Command{
		Use:   "files <session-id> [zip-file]",
		Short: "List a received transfer's files, or get ones that were left out",
		Long: `List the files of a transfer this device receives: one that waits for an
answer, is unfinished, or of which only some files were taken. Name a ZIP file
in it to list what is inside; only the list is fetched for that.

--get asks the sender for files that were left out. It keeps them available
for 7 days, has to be paired and reachable, and to be receiving. So has this
device: run the daemon or the desktop app. Files matched inside a ZIP file are
saved unpacked, in a folder named after it.

For a password protected ZIP file, set ` + passwordEnv + ` or type the
password when asked.`,
		Example: `  halyard files 3dielmmeykqis3srxpre56cy
  halyard files 3dielmmeykqis3srxpre56cy trip/photos.zip
  halyard files 3dielmmeykqis3srxpre56cy --get '*.pdf'
  halyard files 3dielmmeykqis3srxpre56cy --get 'photos.zip/2026/*'`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkPatterns(get); err != nil {
				return err
			}
			names, err := parseRenames(rename)
			if err != nil {
				return err
			}
			if len(names) > 0 && len(get) == 0 {
				return usagef("--rename goes with --get")
			}
			c, err := a.client(cmd.Context())
			if err != nil {
				return err
			}
			if c == nil {
				if len(get) > 0 || len(args) == 2 {
					return usagef("this needs a running daemon or the desktop app, as the sender connects to this device")
				}
				e, err := a.engine()
				if err != nil {
					return err
				}
				defer e.Close()
				fs, err := e.Files(args[0])
				if err != nil {
					return err
				}
				printFiles(a, fs)
				return nil
			}
			fs, err := c.Files(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			inside := func(file int) ([]zipview.Entry, error) { return c.LookInside(cmd.Context(), args[0], file) }
			if len(get) > 0 {
				ch, err := pick(fs, get, inside, zipPassword(a))
				if err != nil {
					return err
				}
				ch.Names = renames(fs, names)
				if err := c.FetchMore(cmd.Context(), args[0], ch); err != nil {
					return err
				}
				info, err := c.Wait(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				a.emit(info, func(w io.Writer) { printSession(w, info) })
				return sessionErr(info)
			}
			if len(args) == 1 {
				printFiles(a, fs)
				return nil
			}
			for _, f := range fs {
				if f.Path != args[1] && path.Base(f.Path) != args[1] {
					continue
				}
				es, err := inside(f.Index)
				if err != nil {
					return err
				}
				a.emit(map[string]any{"files": es}, func(w io.Writer) {
					for _, e := range es {
						note := ""
						switch {
						case e.Saved:
							note = "saved"
						case e.Refused != "":
							note = "can't be taken out"
						case e.Locked:
							note = "password protected"
						}
						printFile(w, e.Size, e.Path, note)
					}
				})
				return nil
			}
			return fmt.Errorf("no file %q in this transfer", args[1])
		},
	}
	c.Flags().StringArrayVar(&get, "get", nil, "get the files matching this pattern from the sender (repeatable)")
	c.Flags().StringArrayVar(&rename, "rename", nil, "with --get, save a file or folder under another name: OLD=NEW (repeatable)")
	return c
}

func printFiles(a *app, fs []engine.SessionFile) {
	a.emit(map[string]any{"files": fs}, func(w io.Writer) {
		for _, f := range fs {
			note := ""
			if f.Saved {
				note = "saved"
			}
			printFile(w, f.Size, f.Path, note)
		}
	})
}

func printFile(w io.Writer, size int64, name, note string) {
	if note != "" {
		note = "  (" + note + ")"
	}
	fmt.Fprintf(w, "%10s  %s%s\n", units.Format(size), name, note)
}
