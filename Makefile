# Makefile pour le développement du provider Terraform Graylog
#
# Commandes principales:
#   make build    - Compile le provider
#   make install  - Installe le provider localement pour les tests
#   make test     - Lance les tests unitaires
#   make testacc  - Lance les tests d'acceptance (nécessite Graylog)

# Variables
BINARY_NAME=terraform-provider-graylog
VERSION=0.1.0
OS_ARCH=$(shell go env GOOS)_$(shell go env GOARCH)

# Répertoire d'installation local pour Terraform
# Terraform cherche les providers dans ~/.terraform.d/plugins/
INSTALL_DIR=~/.terraform.d/plugins/registry.terraform.io/local/graylog/$(VERSION)/$(OS_ARCH)

.PHONY: build install clean test testacc fmt lint

# Compile le provider
build:
	go build -o $(BINARY_NAME)

# Installe le provider localement pour les tests manuels
install: build
	mkdir -p $(INSTALL_DIR)
	cp $(BINARY_NAME) $(INSTALL_DIR)/

# Nettoie les fichiers compilés
clean:
	rm -f $(BINARY_NAME)
	rm -rf ~/.terraform.d/plugins/registry.terraform.io/local/graylog/

# Lance les tests unitaires
test:
	go test -v ./...

# Lance les tests d'acceptance (nécessite un Graylog réel)
# Variables d'environnement requises:
#   GRAYLOG_ENDPOINT - URL de l'API Graylog
#   GRAYLOG_USERNAME - Nom d'utilisateur
#   GRAYLOG_PASSWORD - Mot de passe
testacc:
	TF_ACC=1 go test -v ./... -timeout 120m

# Formate le code Go
fmt:
	go fmt ./...

# Vérifie le code avec golint
lint:
	golangci-lint run

# Télécharge les dépendances
deps:
	go mod tidy
	go mod download

# Génère la documentation (si terraform-plugin-docs est installé)
docs:
	go generate ./...

# Affiche l'aide
help:
	@echo "Commandes disponibles:"
	@echo "  make build    - Compile le provider"
	@echo "  make install  - Installe le provider localement"
	@echo "  make test     - Lance les tests unitaires"
	@echo "  make testacc  - Lance les tests d'acceptance"
	@echo "  make clean    - Nettoie les fichiers"
	@echo "  make deps     - Télécharge les dépendances"
	@echo "  make fmt      - Formate le code"
