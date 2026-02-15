// main.go - Point d'entrée du provider Terraform
//
// Ce fichier initialise le provider Terraform et le connecte au framework.
// Terraform appelle ce binaire comme un plugin RPC.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"terraform-provider-graylog/internal/provider"
)

// Version sera définie au moment du build
var version string = "dev"

func main() {
	var debug bool

	// Flag pour activer le mode debug (utile pour le développement)
	flag.BoolVar(&debug, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	// Options du serveur provider
	opts := providerserver.ServeOpts{
		// Address est l'adresse complète du provider dans le registry Terraform
		// Format: <hostname>/<namespace>/<type>
		Address: "registry.terraform.io/local/graylog",
		Debug:   debug,
	}

	// Démarre le serveur du provider
	// Le framework gère toute la communication RPC avec Terraform
	err := providerserver.Serve(context.Background(), provider.New(version), opts)
	if err != nil {
		log.Fatal(err.Error())
	}
}
