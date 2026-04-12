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
// Data structures for Roles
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
// CRUD methods for Roles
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

// =====================================
// Data structures for Users
// =====================================

// User represents a Graylog user account
type User struct {
	ID          string   `json:"id,omitempty"`
	Username    string   `json:"username"`
	Email       string   `json:"email"`
	FullName    string   `json:"full_name"`
	Password    string   `json:"password,omitempty"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"permissions,omitempty"`
}

// =====================================
// CRUD methods for Users
// =====================================

// GetUser retrieves a user by username
// Endpoint: GET /users/{username}
func (c *GraylogClient) GetUser(username string) (*User, error) {
	url := fmt.Sprintf("%s/users/%s", c.BaseURL, username)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}

	c.setAuth(req)
	req.Header.Set("Accept", "application/json")
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error calling API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	var user User
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}

	return &user, nil
}

// CreateUser creates a new user
// Endpoint: POST /users
func (c *GraylogClient) CreateUser(user *User) (*User, error) {
	url := fmt.Sprintf("%s/users", c.BaseURL)

	jsonData, err := json.Marshal(user)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}

	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error calling API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	// Graylog may not return the full user on creation, so we fetch it
	return c.GetUser(user.Username)
}

// UpdateUser updates an existing user
// Endpoint: PUT /users/{username}
func (c *GraylogClient) UpdateUser(username string, user *User) (*User, error) {
	url := fmt.Sprintf("%s/users/%s", c.BaseURL, username)

	jsonData, err := json.Marshal(user)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	req, err := http.NewRequest("PUT", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}

	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error calling API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	// Fetch the updated user to get the full state
	return c.GetUser(username)
}

// DeleteUser deletes a user
// Endpoint: DELETE /users/{username}
func (c *GraylogClient) DeleteUser(username string) error {
	url := fmt.Sprintf("%s/users/%s", c.BaseURL, username)

	req, err := http.NewRequest("DELETE", url, nil)
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}

	c.setAuth(req)
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("error calling API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	return nil
}
