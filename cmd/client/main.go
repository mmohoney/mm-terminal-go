package main

import (
	"fmt"
	"os"

	"tc/internal/app"
	"tc/internal/term"
)

func main() {
	con, err := term.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "this program needs a console window:", err)
		os.Exit(1)
	}
	a := app.New(con)
	a.Run(con.Events)
	con.Close()
	for _, name := range a.Leftover() {
		fmt.Fprintln(os.Stderr, "could not remove the temporary editor file, delete it yourself:", name)
	}
}
