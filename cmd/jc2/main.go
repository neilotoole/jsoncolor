// Package main contains jc2, a trivial CLI that accepts JSON input either
// via stdin or via "-i path/to/input.json", and outputs JSON
// to stdout, or if "-o path/to/output.json" is set, outputs to that file.
// If -c (colorized) is true, output to stdout will be colorized if possible
// (but never colorized for file output).
//
// It uses jsoncolor/v2, the encoding/json/v2 API. See cmd/jc for the
// encoding/json API. Unlike jc, jc2 keeps the input's key order and numbers
// as they are, because it decodes into a jsontext.Value. It also rejects
// input that json/v2 rejects, such as duplicate names or invalid UTF-8,
// which jc accepts.
//
// Examples:
//
//	$ cat testdata/example.json | jc2
//	$ cat testdata/example.json | jc2 -c=false
package main

import (
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mattn/go-colorable"
	"github.com/neilotoole/jsoncolor/colors"
	"github.com/neilotoole/jsoncolor/internal/outfile"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

var (
	flagPretty     = flag.Bool("p", true, "output pretty JSON")
	flagColorize   = flag.Bool("c", true, "output colorized JSON")
	flagInputFile  = flag.String("i", "", "path to input JSON file")
	flagOutputFile = flag.String("o", "", "path to output JSON file")
)

func printUsage() {
	const msg = `
jc2 is a trivial CLI to demonstrate the neilotoole/jsoncolor/v2 package.
It accepts JSON input, and outputs colorized, prettified JSON.

Example Usage:

  # Pipe a JSON file, using defaults (colorized and prettified); print to stdout
  $ cat testdata/sakila_actor.json | jc2

  # Read input from a JSON file, print to stdout, DO colorize but DO NOT prettify
  $ jc2 -c -p=false -i ./testdata/sakila_actor.json

  # Pipe a JSON input file to jc2, outputting to a specified file; and DO NOT prettify
  $ cat ./testdata/sakila_actor.json | jc2 -p=false -o /tmp/out.json`
	fmt.Fprintln(os.Stderr, msg)
}

func main() {
	flag.Parse()
	if err := doMain(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		printUsage()
		os.Exit(1)
	}
}

func doMain() (err error) {
	if flag.NArg() > 0 {
		// A bool flag takes its value after "=", as in -c=false: in -c false,
		// "false" is an argument, which ends the flags.
		return fmt.Errorf("unexpected arguments: %q", flag.Args())
	}

	var input []byte
	if flagInputFile != nil && *flagInputFile != "" {
		// Read from file, and close it before writing, as the output file
		// may be the same one, which Windows can't replace while it's open.
		if input, err = os.ReadFile(*flagInputFile); err != nil {
			return err
		}
	} else {
		// Probably read from stdin...
		var fi os.FileInfo
		if fi, err = os.Stdin.Stat(); err != nil {
			return err
		}
		if (fi.Mode() & os.ModeCharDevice) != 0 {
			return errors.New("invalid args")
		}
		if input, err = io.ReadAll(os.Stdin); err != nil {
			return err
		}
	}

	// A jsontext.Value holds the input as raw JSON, so its key order and
	// numbers are kept. Decoding it checks that the input is valid JSON,
	// which, by json/v2's rules, has no duplicate names and valid UTF-8.
	var value jsontext.Value
	if err = jsoncolor2.Unmarshal(input, &value); err != nil {
		return fmt.Errorf("invalid input JSON: %w", err)
	}

	var out io.Writer
	toFile := flagOutputFile != nil && *flagOutputFile != ""
	if toFile {
		// Output file is specified via -o flag
		// Open the path as given: cleaning it first could change which file
		// it names, if it has a symlink followed by "..".
		fpath := *flagOutputFile

		// Ensure the parent dir exists. Unlike filepath.Dir, filepath.Split
		// doesn't clean the path.
		dir, file := filepath.Split(fpath)
		if file == "" || file == "." || file == ".." {
			return fmt.Errorf("-o %q must name a file, not a directory", *flagOutputFile)
		}
		if dir != "" {
			if err = os.MkdirAll(dir, os.ModePerm); err != nil {
				return fmt.Errorf("failed to make parent dir for -o %q: %w", *flagOutputFile, err)
			}
		}

		// The output file may also be the input file. An existing file is
		// replaced only once all the output is written, so a failure, such
		// as a full disk, leaves it as it was.
		var f *outfile.File
		if f, err = outfile.Create(fpath); err != nil {
			return fmt.Errorf("failed to open output file specified by -o %q: %w", *flagOutputFile, err)
		}
		defer func() {
			if err != nil {
				f.Abort()
				return
			}
			// Report a failure to close the file, which may lose output.
			err = f.Commit()
		}()
		out = f
	} else {
		// Output file NOT specified via -o flag, use stdout.
		out = os.Stdout
	}

	var opts []jsoncolor2.Options
	if flagPretty != nil && *flagPretty {
		// Pretty-print, i.e. set indent
		opts = append(opts, jsontext.WithIndent("  "))
	}

	// Never color a file, even if FORCE_COLOR is set.
	if !toFile && flagColorize != nil && *flagColorize && colors.IsColorTerminal(out) {
		out = colorable.NewColorable(os.Stdout) // colorable is needed for Windows
		opts = append(opts, jsoncolor2.WithPalette(jsoncolor2.DefaultPalette()))
	}
	// Otherwise we are NOT doing color output: either the flag is not set,
	// or we could be outputting to a file etc. So pass no palette.

	if err = jsoncolor2.MarshalWrite(out, value, opts...); err != nil {
		return err
	}
	// MarshalWrite writes the value only, so end the line here.
	_, err = fmt.Fprintln(out)
	return err
}
