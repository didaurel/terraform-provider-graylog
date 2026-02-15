// client.go - Client HTTP pour l'API Graylog
//
// Ce fichier encapsule toute la logique d'appel à l'API Graylog.
// Il gère l'authentification, la sérialisation JSON, et les erreurs.
package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// AuthType constants pour le type d'authentification
const (
	AuthTypeBasic = "basic"
	AuthTypeToken = "token"
)

// GraylogClient est le client pour communiquer avec l'API Graylog
type GraylogClient struct {
	// URL de base de l'API (ex: https://graylog.example.com/api)
	BaseURL string
	// Type d'authentification (basic ou token)
	AuthType string
	// Credentials pour l'authentification Basic
	Username string
	Password string
	// Token pour l'authentification par token
	Token string
	// Headers personnalisés à ajouter à chaque requête
	Headers map[string]string
	// Client HTTP réutilisable
	HTTPClient *http.Client
}

// NewGraylogClient crée un nouveau client Graylog avec authentification Basic
func NewGraylogClient(baseURL, username, password string) *GraylogClient {
	return &GraylogClient{
		BaseURL:    baseURL,
		AuthType:   AuthTypeBasic,
		Username:   username,
		Password:   password,
		Headers:    make(map[string]string),
		HTTPClient: &http.Client{},
	}
}

// NewGraylogClientWithToken crée un nouveau client Graylog avec authentification par token
func NewGraylogClientWithToken(baseURL, token string) *GraylogClient {
	return &GraylogClient{
		BaseURL:    baseURL,
		AuthType:   AuthTypeToken,
		Token:      token,
		Headers:    make(map[string]string),
		HTTPClient: &http.Client{},
	}
}

// AddHeader ajoute un header personnalisé qui sera envoyé avec chaque requête
func (c *GraylogClient) AddHeader(key, value string) {
	if c.Headers == nil {
		c.Headers = make(map[string]string)
	}
	c.Headers[key] = value
}

// setAuth configure l'authentification sur la requête
func (c *GraylogClient) setAuth(req *http.Request) {
	switch c.AuthType {
	case AuthTypeToken:
		req.Header.Set("Authorization", "Bearer "+c.Token)
	default:
		req.SetBasicAuth(c.Username, c.Password)
	}
}

// setHeaders ajoute les headers personnalisés à la requête
func (c *GraylogClient) setHeaders(req *http.Request) {
	// Header CSRF requis par Graylog pour les requêtes POST/PUT/DELETE
	req.Header.Set("X-Requested-By", "terraform-provider-graylog")

	for key, value := range c.Headers {
		req.Header.Set(key, value)
	}
}

// =====================================
// Structures de données pour les Roles
// =====================================

// Role représente un rôle Graylog
type Role struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	ReadOnly    bool     `json:"read_only"`
}

// RolesResponse représente la réponse de l'API pour la liste des rôles
type RolesResponse struct {
	Roles []Role `json:"roles"`
	Total int    `json:"total"`
}

// =====================================
// Méthodes CRUD pour les Roles
// =====================================

// GetRole récupère un rôle par son nom
// Endpoint: GET /roles/{rolename}
func (c *GraylogClient) GetRole(name string) (*Role, error) {
	url := fmt.Sprintf("%s/roles/%s", c.BaseURL, name)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("erreur création requête: %w", err)
	}

	// Authentification
	c.setAuth(req)
	// Graylog API utilise JSON
	req.Header.Set("Accept", "application/json")
	// Headers personnalisés
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("erreur appel API: %w", err)
	}
	defer resp.Body.Close()

	// Vérifie le code de retour
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // Rôle non trouvé (pas une erreur)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	// Décode la réponse JSON
	var role Role
	if err := json.NewDecoder(resp.Body).Decode(&role); err != nil {
		return nil, fmt.Errorf("erreur décodage JSON: %w", err)
	}

	return &role, nil
}

// CreateRole crée un nouveau rôle
// Endpoint: POST /roles
func (c *GraylogClient) CreateRole(role *Role) (*Role, error) {
	url := fmt.Sprintf("%s/roles", c.BaseURL)

	// Sérialise le rôle en JSON
	jsonData, err := json.Marshal(role)
	if err != nil {
		return nil, fmt.Errorf("erreur sérialisation JSON: %w", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("erreur création requête: %w", err)
	}

	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("erreur appel API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	// Graylog retourne le rôle créé
	var createdRole Role
	if err := json.NewDecoder(resp.Body).Decode(&createdRole); err != nil {
		return nil, fmt.Errorf("erreur décodage JSON: %w", err)
	}

	return &createdRole, nil
}

// UpdateRole met à jour un rôle existant
// Endpoint: PUT /roles/{rolename}
func (c *GraylogClient) UpdateRole(name string, role *Role) (*Role, error) {
	url := fmt.Sprintf("%s/roles/%s", c.BaseURL, name)

	jsonData, err := json.Marshal(role)
	if err != nil {
		return nil, fmt.Errorf("erreur sérialisation JSON: %w", err)
	}

	req, err := http.NewRequest("PUT", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("erreur création requête: %w", err)
	}

	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("erreur appel API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	var updatedRole Role
	if err := json.NewDecoder(resp.Body).Decode(&updatedRole); err != nil {
		return nil, fmt.Errorf("erreur décodage JSON: %w", err)
	}

	return &updatedRole, nil
}

// DeleteRole supprime un rôle
// Endpoint: DELETE /roles/{rolename}
func (c *GraylogClient) DeleteRole(name string) error {
	url := fmt.Sprintf("%s/roles/%s", c.BaseURL, name)

	req, err := http.NewRequest("DELETE", url, nil)
	if err != nil {
		return fmt.Errorf("erreur création requête: %w", err)
	}

	c.setAuth(req)
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("erreur appel API: %w", err)
	}
	defer resp.Body.Close()

	// 204 No Content = succès de la suppression
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	return nil
}
