// main.go - Terraform provider entry point
//
// This file initializes the Terraform provider and connects it to the
// framework. Terraform invokes this binary as an RPC plugin.
package main

// --provider-name is explicit (instead of relying on tfplugindocs' default,
// which infers it from the directory name) so doc generation keeps working
// correctly even if this repo's local directory name doesn't exactly match
// "terraform-provider-graylog" (e.g. a clone checked out under a different
// folder name).
//go:generate go tool tfplugindocs generate --provider-name graylog

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/didaurel/terraform-provider-graylog/internal/provider"
)

// version and commit are set at build time via -ldflags (see .goreleaser.yml)
var (
	version string = "dev"
	commit  string = "none"
)

func main() {
	var debug bool

	// Flag to enable debug mode (useful for development)
	flag.BoolVar(&debug, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	log.Printf("terraform-provider-graylog version=%s commit=%s", version, commit)

	// Provider server options
	opts := providerserver.ServeOpts{
		// Address is the provider's real address once published to the
		// registry (<hostname>/<namespace>/<type> — namespace matches
		// the GitHub account this repo lives under). Local development
		// doesn't read this at all: dev_overrides in ~/.tofurc maps a
		// source address straight to this binary's path, bypassing any
		// registry lookup, so changing this never affects local testing.
		Address: "registry.terraform.io/didaurel/graylog",
		Debug:   debug,
	}

	// Start the provider server
	// The framework handles all RPC communication with Terraform
	err := providerserver.Serve(context.Background(), provider.New(version), opts)
	if err != nil {
		log.Fatal(err.Error())
	}
}
