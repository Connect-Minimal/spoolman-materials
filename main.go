// Command minimal-spoolman-materials serves the PCL extension over standard input and output.
package main

import (
	"io"
	"log"
	"os"

	"spoolman-materials.connect-minimal.nebhale.com/internal/materials"
)

type stdio struct {
	io.ReadCloser
	io.Writer
}

func main() {
	if err := materials.Serve(stdio{os.Stdin, os.Stdout}); err != nil {
		log.Fatal(err)
	}
}
