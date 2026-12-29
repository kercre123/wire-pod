package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

var modelsClient = &http.Client{Timeout: 15 * time.Second}

var openAIChatModel = regexp.MustCompile(`^(gpt-|chatgpt-|o\d)`)
var openAINotChat = regexp.MustCompile(`audio|realtime|transcribe|tts|image|search|instruct|codex|deep-research|-pro`)

type llmModel struct {
	ID      string `json:"id"`
	Type    string `json:"type,omitempty"`
	Created int64  `json:"created"`
}

func listKnowledgeModels(r *http.Request) (any, error) {
	var request struct {
		Provider string `json:"provider"`
		Key      string `json:"key"`
		Endpoint string `json:"endpoint"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	base := ""
	switch request.Provider {
	case "openai":
		base = "https://api.openai.com/v1"
	case "together":
		base = "https://api.together.xyz/v1"
	case "custom":
		if !validEndpoint(request.Endpoint) {
			return nil, badRequest("invalid_endpoint", "the address must start with http:// or https://")
		}
		base = strings.TrimRight(strings.TrimSpace(request.Endpoint), "/")
	default:
		return nil, badRequest("invalid_provider", "this provider doesn't have a model list")
	}
	saved := vars.Config().Knowledge
	sameService := request.Provider == saved.Provider
	if request.Provider == "custom" && request.Endpoint != saved.Endpoint {
		sameService = false
	}
	key := newKey(saved.Key, request.Key, sameService)
	if key == "" && request.Provider != "custom" {
		return nil, badRequest("key_required", "enter an API key first")
	}
	models, err := listModels(r, base, key)
	if err != nil {
		return nil, &Error{http.StatusBadGateway, "provider_error", err.Error()}
	}
	return chatModels(request.Provider, models), nil
}

func listModels(r *http.Request, base, key string) ([]llmModel, error) {
	req, err := http.NewRequestWithContext(r.Context(), "GET", base+"/models", nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := modelsClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("the API key wasn't accepted")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server replied with %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var models []llmModel
	if json.Unmarshal(body, &models) == nil {
		return models, nil
	}
	var wrapped struct {
		Data []llmModel `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, errors.New("the server didn't reply with a model list")
	}
	return wrapped.Data, nil
}

func chatModels(provider string, models []llmModel) []string {
	models = slices.DeleteFunc(models, func(m llmModel) bool {
		switch provider {
		case "openai":
			return !openAIChatModel.MatchString(m.ID) || openAINotChat.MatchString(m.ID)
		case "together":
			return m.Type != "" && m.Type != "chat"
		}
		return m.ID == ""
	})
	slices.SortFunc(models, func(a, b llmModel) int {
		if provider == "openai" && a.Created != b.Created {
			return int(b.Created - a.Created)
		}
		return strings.Compare(strings.ToLower(a.ID), strings.ToLower(b.ID))
	})
	ids := []string{}
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	return ids
}
