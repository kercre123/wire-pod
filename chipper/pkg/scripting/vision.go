package scripting

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"github.com/sashabaranov/go-openai"
	lua "github.com/yuin/gopher-lua"
)

/*

describeCamera(question string) (description string)
	-	takes a photo with the robot's camera and asks a vision model about it, e.g. for a
		"What's this?" custom intent. question is optional (default "What's this?").
		Returns one or two short sentences for sayText, or "" if it failed (see the logs).
		Blocks while it works, usually 2-5 seconds.

	It uses the knowledge graph's provider and API key from the web interface:
		together: model moonshotai/Kimi-K3 (Together's serverless vision models change; see
		          https://docs.together.ai/docs/vision-overview)
		openai:   the knowledge graph model (it must accept images)
		custom:   the knowledge graph endpoint and model (it must accept images)

	Optional environment overrides:
		VISION_MODEL             model id
		VISION_URL               OpenAI-compatible base URL
		VISION_KEY               API key
		VISION_REASONING_EFFORT  e.g. "low" for thinking models ("low" by default on together)

	Example custom intent ("what's this", "what am I holding"), as its Lua script:

		assumeBehaviorControl(20)
		playAnimation("anim_photo_shutter_01")
		local answer = describeCamera("What's this?")
		if answer ~= "" then
		  sayText(answer)
		else
		  sayText("Sorry, I couldn't make that out.")
		end
		releaseBehaviorControl()

*/

const visionTimeout = 25 * time.Second

func envOr(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

func describeCamera(L *lua.LState) int {
	question := strings.TrimSpace(L.OptString(1, ""))
	if question == "" {
		question = "What's this?"
	}
	answer, err := DescribeCamera(gRfLS(L).Conn, question)
	if err != nil {
		logger.LogUI("LUA: describeCamera: " + err.Error())
		answer = ""
	}
	L.Push(lua.LString(answer))
	return 1
}

// visionClient picks the endpoint, key, model and reasoning effort for describeCamera.
func visionClient() (*openai.Client, string, string, error) {
	kg := vars.Config().Knowledge
	var baseURL, model, effort string
	switch kg.Provider {
	case "together":
		baseURL, model, effort = "https://api.together.xyz/v1", "moonshotai/Kimi-K3", "low"
	case "custom":
		baseURL, model = kg.Endpoint, kg.Model
	case "openai":
		baseURL, model = "https://api.openai.com/v1", kg.Model
	}
	baseURL = envOr("VISION_URL", baseURL)
	model = envOr("VISION_MODEL", model)
	effort = envOr("VISION_REASONING_EFFORT", effort)
	key := envOr("VISION_KEY", kg.Key)
	if baseURL == "" || model == "" || key == "" {
		return nil, "", "", fmt.Errorf("no vision model: set up the knowledge graph (together, openai or custom) or VISION_URL, VISION_MODEL and VISION_KEY")
	}
	conf := openai.DefaultConfig(key)
	conf.BaseURL = baseURL
	return openai.NewClientWithConfig(conf), model, effort, nil
}

// DescribeCamera takes a photo with the robot's camera and asks a vision model about it.
func DescribeCamera(conn vectorpb.ExternalInterfaceClient, question string) (string, error) {
	start := time.Now()
	client, model, effort, err := visionClient()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), visionTimeout)
	defer cancel()

	img, err := conn.CaptureSingleImage(ctx, &vectorpb.CaptureSingleImageRequest{EnableHighResolution: false})
	if err != nil {
		return "", fmt.Errorf("taking the photo: %w", err)
	}
	if img == nil || len(img.Data) == 0 {
		return "", fmt.Errorf("the camera returned no image")
	}
	shot := time.Since(start)

	name := strings.TrimSpace(vars.Config().Knowledge.RobotName)
	if name == "" {
		name = "Vector"
	}
	prompt := fmt.Sprintf("You are %s, a small robot looking through your own camera. "+
		"Someone just asked you: %q. Answer in one or two short spoken sentences, naming the main "+
		"thing in front of you first. Speak naturally as yourself: no lists, no markdown, no emoji. "+
		"If the picture is too dark or blurry to tell, say so.", name, question)

	req := openai.ChatCompletionRequest{
		Model:               model,
		MaxCompletionTokens: 1500, // thinking models use some before they answer
		Messages: []openai.ChatCompletionMessage{{
			Role: openai.ChatMessageRoleUser,
			MultiContent: []openai.ChatMessagePart{
				{Type: openai.ChatMessagePartTypeText, Text: prompt},
				{Type: openai.ChatMessagePartTypeImageURL, ImageURL: &openai.ChatMessageImageURL{
					URL:    "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img.Data),
					Detail: openai.ImageURLDetailLow,
				}},
			},
		}},
	}
	if effort != "" && effort != "none" {
		req.ReasoningEffort = effort
	}
	resp, err := client.CreateChatCompletion(ctx, req)
	if err != nil {
		return "", fmt.Errorf("asking %s: %w", model, err)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("%s gave no answer", model)
	}
	answer := strings.TrimSpace(resp.Choices[0].Message.Content)
	answer = strings.NewReplacer("*", "", "#", "", "\n", " ").Replace(answer)
	logger.Println(fmt.Sprintf("describeCamera: photo %d bytes in %v, %s answered in %v: %s",
		len(img.Data), shot.Round(time.Millisecond), model,
		(time.Since(start) - shot).Round(time.Millisecond), answer))
	return answer, nil
}
