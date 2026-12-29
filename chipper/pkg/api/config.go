package api

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

const (
	modeEscapePod = "escape_pod"
	modeIP        = "ip"
)

var (
	knowledgeProviders = []string{"", "openai", "together", "houndify", "custom"}
	weatherProviders   = []string{"", "openweathermap.org", "weatherapi.com"}
)

type Config struct {
	SetupDone  bool             `json:"setup_done"`
	Speech     SpeechConfig     `json:"speech"`
	Connection ConnectionConfig `json:"connection"`
	Knowledge  KnowledgeConfig  `json:"knowledge"`
	Weather    WeatherConfig    `json:"weather"`
}

type SpeechConfig struct {
	Engine   string `json:"engine"`
	Language string `json:"language"`
}

type ConnectionConfig struct {
	Mode string `json:"mode"`
	Port int    `json:"port"`
}

type KnowledgeConfig struct {
	Provider         string `json:"provider"`
	Key              string `json:"key,omitempty"`
	HasKey           bool   `json:"has_key"`
	ClientID         string `json:"client_id"`
	Endpoint         string `json:"endpoint"`
	Model            string `json:"model"`
	Prompt           string `json:"prompt"`
	Voice            string `json:"voice"`
	VoiceWithEnglish bool   `json:"voice_with_english"`
	AnswerUnmatched  bool   `json:"answer_unmatched"`
	Actions          bool   `json:"actions"`
	RememberChats    bool   `json:"remember_chats"`
}

type WeatherConfig struct {
	Provider string `json:"provider"`
	Key      string `json:"key,omitempty"`
	HasKey   bool   `json:"has_key"`
}

var configMu sync.Mutex

func currentConfig() Config {
	saved := vars.Config()
	mode := modeIP
	if saved.Server.EPConfig {
		mode = modeEscapePod
	}
	port, _ := strconv.Atoi(saved.Server.Port)
	config := Config{
		SetupDone:  saved.PastInitialSetup,
		Speech:     SpeechConfig{Engine: saved.STT.Service, Language: saved.STT.Language},
		Connection: ConnectionConfig{Mode: mode, Port: port},
		Knowledge: KnowledgeConfig{
			HasKey:           saved.Knowledge.Key != "",
			ClientID:         saved.Knowledge.ID,
			Endpoint:         saved.Knowledge.Endpoint,
			Model:            saved.Knowledge.Model,
			Prompt:           saved.Knowledge.OpenAIPrompt,
			Voice:            saved.Knowledge.OpenAIVoice,
			VoiceWithEnglish: saved.Knowledge.OpenAIVoiceWithEnglish,
			AnswerUnmatched:  saved.Knowledge.IntentGraph,
			Actions:          saved.Knowledge.CommandsEnable,
			RememberChats:    saved.Knowledge.SaveChat,
		},
		Weather: WeatherConfig{HasKey: saved.Weather.Key != ""},
	}
	if saved.Knowledge.Enable {
		config.Knowledge.Provider = saved.Knowledge.Provider
	}
	if saved.Weather.Enable {
		config.Weather.Provider = saved.Weather.Provider
	}
	return config
}

func getConfig(r *http.Request) (any, error) {
	return currentConfig(), nil
}

func changeConfig(r *http.Request) (any, error) {
	configMu.Lock()
	defer configMu.Unlock()
	old := currentConfig()
	changed := old
	request := struct {
		Knowledge *KnowledgeConfig `json:"knowledge"`
		Weather   *WeatherConfig   `json:"weather"`
	}{&changed.Knowledge, &changed.Weather}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	if err := checkKnowledge(changed.Knowledge); err != nil {
		return nil, err
	}
	if !slices.Contains(weatherProviders, changed.Weather.Provider) {
		return nil, badRequest("invalid_provider", "unknown weather provider: "+changed.Weather.Provider)
	}
	vars.UpdateConfig(func(c *vars.APIConfig) {
		if changed.Knowledge != old.Knowledge {
			saveKnowledge(c, old.Knowledge, changed.Knowledge)
		}
		if changed.Weather != old.Weather {
			saveWeather(c, old.Weather, changed.Weather)
		}
	})
	vars.WriteConfigToDisk()
	return currentConfig(), nil
}

func checkKnowledge(knowledge KnowledgeConfig) error {
	if !slices.Contains(knowledgeProviders, knowledge.Provider) {
		return badRequest("invalid_provider", "unknown knowledge provider: "+knowledge.Provider)
	}
	if knowledge.Provider == "custom" && !validEndpoint(knowledge.Endpoint) {
		return badRequest("invalid_endpoint", "the address must start with http:// or https://")
	}
	return nil
}

func validEndpoint(endpoint string) bool {
	address, err := url.Parse(strings.TrimSpace(endpoint))
	return err == nil && address.Host != "" && (address.Scheme == "http" || address.Scheme == "https")
}

func newKey(savedKey, submittedKey string, sameService bool) string {
	if submittedKey != "" {
		return strings.TrimSpace(submittedKey)
	}
	if sameService {
		return savedKey
	}
	return ""
}

func saveKnowledge(c *vars.APIConfig, old, changed KnowledgeConfig) {
	sameService := changed.Provider == old.Provider
	if changed.Provider == "custom" && changed.Endpoint != old.Endpoint {
		sameService = false
	}
	c.Knowledge.Enable = changed.Provider != ""
	c.Knowledge.Provider = changed.Provider
	c.Knowledge.Key = newKey(c.Knowledge.Key, changed.Key, sameService)
	c.Knowledge.ID = changed.ClientID
	c.Knowledge.Endpoint = strings.TrimSpace(changed.Endpoint)
	c.Knowledge.Model = changed.Model
	if changed.Provider != old.Provider && changed.Model == old.Model {
		c.Knowledge.Model = ""
	}
	c.Knowledge.OpenAIPrompt = changed.Prompt
	c.Knowledge.OpenAIVoice = changed.Voice
	c.Knowledge.OpenAIVoiceWithEnglish = changed.VoiceWithEnglish
	c.Knowledge.IntentGraph = changed.AnswerUnmatched
	c.Knowledge.CommandsEnable = changed.Actions
	c.Knowledge.SaveChat = changed.RememberChats
}

func saveWeather(c *vars.APIConfig, old, changed WeatherConfig) {
	c.Weather.Enable = changed.Provider != ""
	c.Weather.Provider = changed.Provider
	c.Weather.Key = newKey(c.Weather.Key, changed.Key, changed.Provider == old.Provider)
}

func deleteChats(r *http.Request) (any, error) {
	vars.ClearRememberedChats()
	return nil, nil
}
