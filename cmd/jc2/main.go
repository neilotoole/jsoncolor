// Package main contains jc2, a trivial CLI that accepts JSON input either
// via stdin or via "-i path/to/input.json", and outputs JSON
// to stdout, or if "-o path/to/output.json" is set, outputs to that file.
// If -c (colorized) is true, output to stdout will be colorized if possible
// (but never colorized for file output).
//
// It uses jsoncolor/v2, the encoding/json/v2 API. See cmd/jc for the
// encoding/json API. Unlike jc, jc2 keeps the input's key order and numbers
// as they are, because it decodes into a jsontext.Value.
//
// Examples:
//
//	$ cat example.json | jc2
//	$ cat example.json | jc2 -c=false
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
	"github.com/neilotoole/jsoncolor"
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

func doMain() error {
	var in io.Reader
	if flagInputFile != nil && *flagInputFile != "" {
		// Read from file
		f, err := os.Open(*flagInputFile)
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	} else {
		// Probably read from stdin...
		fi, err := os.Stdin.Stat()
		if err != nil {
			return err
		}
		if (fi.Mode() & os.ModeCharDevice) != 0 {
			return errors.New("invalid args")
		}
		in = os.Stdin
	}

	// A jsontext.Value holds the input as raw JSON, so its key order and
	// numbers are kept. Decoding it checks that the input is valid JSON.
	var value jsontext.Value
	if err := jsoncolor2.UnmarshalRead(in, &value); err != nil {
		return fmt.Errorf("invalid input JSON: %w", err)
	}

	var out io.Writer
	if flagOutputFile != nil && *flagOutputFile != "" {
		// Output file is specified via -o flag
		fpath, err := filepath.Abs(*flagOutputFile)
		if err != nil {
			return fmt.Errorf("failed to get absolute path for -o %q: %w", *flagOutputFile, err)
		}

		// Ensure the parent dir exists
		if err = os.MkdirAll(filepath.Dir(fpath), os.ModePerm); err != nil {
			return fmt.Errorf("failed to make parent dir for -o %q: %w", *flagOutputFile, err)
		}

		f, err := os.Create(fpath)
		if err != nil {
			return fmt.Errorf("failed to open output file specified by -o %q: %w", *flagOutputFile, err)
		}
		defer f.Close()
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

	// jsoncolor/v2 shares the root package's terminal detection.
	if flagColorize != nil && *flagColorize && jsoncolor.IsColorTerminal(out) {
		outFile, _ := out.(*os.File)
		out = colorable.NewColorable(outFile) // colorable is needed for Windows
		opts = append(opts, jsoncolor2.WithPalette(jsoncolor2.DefaultPalette()))
	}
	// Otherwise we are NOT doing color output: either the flag is not set,
	// or we could be outputting to a file etc. So pass no palette.

	if err := jsoncolor2.MarshalWrite(out, value, opts...); err != nil {
		return err
	}
	// MarshalWrite writes the value only, so end the line here.
	_, err := fmt.Fprintln(out)
	return err
}
