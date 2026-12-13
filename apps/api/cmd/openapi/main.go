package main

import (
	"fmt"
	"os"

	interfaceshttp "github.com/bow/intraview/apps/api/internal/interfaces/http"
)

func main() {
	spec, err := interfaceshttp.GenerateOpenAPI(interfaceshttp.Dependencies{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate openapi: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(spec))
}
