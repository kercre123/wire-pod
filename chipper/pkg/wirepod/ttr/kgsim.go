package wirepod_ttr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/fforchino/vector-go-sdk/pkg/vector"
	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/botconn"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"github.com/sashabaranov/go-openai"
)

func Remember(user, ai openai.ChatCompletionMessage, esn string) {
	vars.UpdateRememberedChat(esn, func(chat *vars.RememberedChat) {
		if len(chat.Chats) >= 16 {
			chat.Chats = slices.Clone(chat.Chats[len(chat.Chats)-14:])
		}
		chat.Chats = append(chat.Chats, user, ai)
	})
}

func isMn(r rune) bool {
	// Remove the characters that are not related to Vietnamese.
	// Retain the tonal marks and diacritics such as the circumflex, ơ, and ư in Vietnamese.
	keepMarks := []rune{
		'\u0300', // Dấu huyền
		'\u0301', // Dấu sắc
		'\u0303', // Dấu ngã
		'\u0309', // Dấu hỏi
		'\u0323', // Dấu nặng
		'\u0302', // Dấu mũ (â, ê, ô)
		'\u031B', // Dấu ơ và ư
		'\u0306', // Dấu trầm
	}
	if unicode.Is(unicode.Mn, r) {
		for _, mark := range keepMarks {
			if r == mark {
				return false
			}
		}
		return true
	}
	return false
}

func removeSpecialCharacters(str string) string {

	// these two lines create a transformation that decomposes characters, removes non-spacing marks (like diacritics), and then recomposes the characters, effectively removing special characters
	t := transform.Chain(norm.NFD, transform.RemoveFunc(isMn), norm.NFC)
	result, _, _ := transform.String(t, str)

	// Define the regular expression to match special characters
	re := regexp.MustCompile(`[&^*#@]`)

	// Replace special characters with an empty string
	result = removeEmojis(re.ReplaceAllString(result, ""))

	// Replace special characters with ASCII
	// * COPY/PASTE TO ADD MORE CHARACTERS:
	//   result = strings.ReplaceAll(result, "", "")
	result = strings.ReplaceAll(result, "‘", "'")
	result = strings.ReplaceAll(result, "’", "'")
	result = strings.ReplaceAll(result, "“", "\"")
	result = strings.ReplaceAll(result, "”", "\"")
	result = strings.ReplaceAll(result, "—", "-")
	result = strings.ReplaceAll(result, "–", "-")
	result = strings.ReplaceAll(result, "…", "...")
	result = strings.ReplaceAll(result, "\u00A0", " ")
	result = strings.ReplaceAll(result, "•", "*")
	result = strings.ReplaceAll(result, "¼", "1/4")
	result = strings.ReplaceAll(result, "½", "1/2")
	result = strings.ReplaceAll(result, "¾", "3/4")
	result = strings.ReplaceAll(result, "×", "x")
	result = strings.ReplaceAll(result, "÷", "/")
	result = strings.ReplaceAll(result, "ç", "c")
	result = strings.ReplaceAll(result, "©", "(c)")
	result = strings.ReplaceAll(result, "®", "(r)")
	result = strings.ReplaceAll(result, "™", "(tm)")
	result = strings.ReplaceAll(result, "@", "(a)")
	result = strings.ReplaceAll(result, " AI ", " A. I. ")
	return result
}

func removeEmojis(input string) string {
	// a mess, but it works!
	re := regexp.MustCompile(`[\x{1F600}-\x{1F64F}]|[\x{1F300}-\x{1F5FF}]|[\x{1F680}-\x{1F6FF}]|[\x{1F1E0}-\x{1F1FF}]|[\x{2600}-\x{26FF}]|[\x{2700}-\x{27BF}]|[\x{1F900}-\x{1F9FF}]|[\x{1F004}]|[\x{1F0CF}]|[\x{1F18E}]|[\x{1F191}-\x{1F251}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]|[\x{1F004}-\x{1F0CF}]|[\x{1F191}-\x{1F251}]|[\x{2B50}]`)
	result := re.ReplaceAllString(input, "")
	return result
}

// samplerSettings returns temperature/top_p for the custom provider; 0 (unset) means 1.
func samplerSettings() (float32, float32) {
	temp, topP := float32(1), float32(1)
	if vars.APIConfig.Knowledge.Provider == "custom" {
		if vars.APIConfig.Knowledge.Temperature > 0 {
			temp = vars.APIConfig.Knowledge.Temperature
		}
		if vars.APIConfig.Knowledge.TopP > 0 {
			topP = vars.APIConfig.Knowledge.TopP
		}
	}
	return temp, topP
}

func CreateAIReq(transcribedText, esn string, gpt3tryagain, isKG bool) openai.ChatCompletionRequest {
	defaultPrompt := "You are a helpful, animated robot called Vector. Keep the response concise yet informative."

	var nChat []openai.ChatCompletionMessage

	smsg := openai.ChatCompletionMessage{
		Role: openai.ChatMessageRoleSystem,
	}
	if strings.TrimSpace(vars.Config().Knowledge.OpenAIPrompt) != "" {
		smsg.Content = strings.TrimSpace(vars.Config().Knowledge.OpenAIPrompt)
	} else {
		smsg.Content = defaultPrompt
	}

	var model string

	if gpt3tryagain {
		model = openai.GPT3Dot5Turbo
	} else if vars.Config().Knowledge.Provider == "openai" {
		model = openai.GPT4oMini
		if m := strings.TrimSpace(vars.Config().Knowledge.Model); m != "" {
			model = m
		}
		logger.Println("Using " + model)
	} else {
		logger.Println("Using " + vars.Config().Knowledge.Model)
		model = vars.Config().Knowledge.Model
	}

	smsg.Content = CreatePrompt(smsg.Content, model, isKG)

	nChat = append(nChat, smsg)
	if vars.Config().Knowledge.SaveChat {
		rchat := vars.GetRememberedChat(esn)
		logger.Println("Using remembered chats, length of " + fmt.Sprint(len(rchat.Chats)) + " messages")
		nChat = append(nChat, rchat.Chats...)
	}
	nChat = append(nChat, openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleUser,
		Content: transcribedText,
	})

	temp, topP := samplerSettings()
	aireq := openai.ChatCompletionRequest{
		Model:               model,
		MaxCompletionTokens: 2048,
		Temperature:         temp,
		TopP:                topP,
		FrequencyPenalty:    0,
		PresencePenalty:     0,
		Messages:            nChat,
		Stream:              true,
	}
	return aireq
}

func findSentenceEnd(text string) (int, string) {
	seps := []string{"...", ".'", ".\"", ".", "?", "!"}
	depth := 0
	for i := 0; i < len(text); i++ {
		if strings.HasPrefix(text[i:], "{{") {
			depth++
			i++
			continue
		}
		if strings.HasPrefix(text[i:], "}}") {
			if depth > 0 {
				depth--
			}
			i++
			continue
		}
		if depth > 0 {
			continue
		}
		for _, sep := range seps {
			if strings.HasPrefix(text[i:], sep) {
				return i, sep
			}
		}
	}
	return -1, ""
}

func newLLMClient(defaultTogetherModel string) (*openai.Client, error) {
	knowledge := vars.Config().Knowledge
	conf := openai.DefaultConfig(knowledge.Key)
	switch knowledge.Provider {
	case "together":
		if knowledge.Model == "" {
			vars.UpdateConfig(func(c *vars.APIConfig) {
				c.Knowledge.Model = defaultTogetherModel
			})
			vars.WriteConfigToDisk()
		}
		conf.BaseURL = "https://api.together.xyz/v1"
	case "custom":
		conf.BaseURL = knowledge.Endpoint
	case "openai":
	default:
		return nil, errors.New("provider can't be used for LLM requests: " + knowledge.Provider)
	}
	return openai.NewClientWithConfig(conf), nil
}

func streamSentences(ctx context.Context, stream *openai.ChatCompletionStream, sentences chan<- string, esn string, userMsg openai.ChatCompletionMessage) {
	defer close(sentences)
	defer stream.Close()
	var fullRespText string
	var fullRespSlice []string
	pushSentence := func(sentence string) {
		fullRespSlice = append(fullRespSlice, sentence)
		select {
		case sentences <- sentence:
		case <-ctx.Done():
		}
	}
	for {
		response, err := stream.Recv()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				logger.Println("Stream error: " + err.Error())
			}
			break
		}
		if len(response.Choices) == 0 {
			continue
		}
		fullRespText = fullRespText + removeSpecialCharacters(response.Choices[0].Delta.Content)
		for {
			idx, sep := findSentenceEnd(fullRespText)
			if idx == -1 {
				break
			}
			sentence := strings.TrimSpace(fullRespText[:idx+len(sep)])
			fullRespText = fullRespText[idx+len(sep):]
			pushSentence(sentence)
		}
	}
	if strings.TrimSpace(fullRespText) != "" {
		logger.Println("LLM debug: there is content after the last punctuation mark")
		pushSentence(strings.TrimSpace(fullRespText))
	}
	if len(fullRespSlice) == 0 {
		logger.Println("LLM returned no response")
		return
	}
	newStr := strings.Join(fullRespSlice, " ")
	if vars.Config().Knowledge.SaveChat {
		Remember(userMsg,
			openai.ChatCompletionMessage{
				Role:    openai.ChatMessageRoleAssistant,
				Content: newStr,
			},
			esn)
	}
	logger.LogUI("LLM response for " + esn + ": " + newStr)
	logger.Println("LLM stream finished")
}

func loopAnimation(ctx context.Context, robot *vector.Vector, animation string, delay time.Duration) func() {
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for loopCtx.Err() == nil {
			_, err := robot.Conn.PlayAnimation(
				ctx,
				&vectorpb.PlayAnimationRequest{
					Animation: &vectorpb.Animation{
						Name: animation,
					},
					Loops: 1,
				},
			)
			wait := delay
			if err != nil && wait == 0 {
				wait = time.Second / 10
			}
			time.Sleep(wait)
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func StreamingKGSim(req interface{}, esn string, transcribedText string, isKG bool) (string, error) {
	start := make(chan bool)
	stop := make(chan bool, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	robot, err := botconn.Get(esn)
	if err != nil {
		return err.Error(), err
	}
	_, err = robot.Conn.BatteryState(ctx, &vectorpb.BatteryStateRequest{})
	if err != nil {
		return "", err
	}
	stopSearching := func() {}
	if isKG {
		BControl(robot, ctx, start, stop)
		stopSearching = loopAnimation(ctx, robot, "anim_knowledgegraph_searching_01", time.Second/3)
	}
	fail := func(err error) (string, error) {
		if isKG {
			stopSearching()
			signalStop(stop)
			time.Sleep(time.Second / 3)
			KGSim(esn, "There was an error getting data from the L. L. M.")
		}
		return "", err
	}
	c, err := newLLMClient("meta-llama/Llama-3-70b-chat-hf")
	if err != nil {
		return fail(err)
	}

	aireq := CreateAIReq(transcribedText, esn, false, isKG)

	stream, err := c.CreateChatCompletionStream(ctx, aireq)
	if err != nil {
		log.Printf("Error creating chat completion stream: %v", err)
		if !strings.Contains(err.Error(), "does not exist") || vars.Config().Knowledge.Provider != "openai" {
			return fail(err)
		}
		logger.Println("GPT-4 model cannot be accessed with this API key. You likely need to add more than $5 dollars of funds to your OpenAI account.")
		logger.LogUI("GPT-4 model cannot be accessed with this API key. You likely need to add more than $5 dollars of funds to your OpenAI account.")
		aireq = CreateAIReq(transcribedText, esn, true, isKG)
		logger.Println("Falling back to " + aireq.Model)
		logger.LogUI("Falling back to " + aireq.Model)
		stream, err = c.CreateChatCompletionStream(ctx, aireq)
		if err != nil {
			logger.Println("OpenAI still not returning a response even after falling back. Erroring.")
			return fail(err)
		}
	}
	nChat := append(aireq.Messages, openai.ChatCompletionMessage{
		Role: openai.ChatMessageRoleAssistant,
	})
	fmt.Println("LLM stream response: ")
	sentences := make(chan string, 256)
	go streamSentences(ctx, stream, sentences, esn, openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleUser,
		Content: transcribedText,
	})
	sentence, ok := <-sentences
	if !ok {
		return fail(errors.New("llm returned no response"))
	}
	if !isKG {
		IntentPass(req, "intent_greeting_hello", transcribedText, map[string]string{}, false)
	}
	time.Sleep(time.Millisecond * 200)
	if !isKG {
		BControl(robot, ctx, start, stop)
	}
	speakCtx, stopSpeaking := context.WithCancel(ctx)
	defer stopSpeaking()
	go func() {
		if InterruptKGSimWhenTouchedOrWaked(speakCtx, robot) {
			signalStop(stop)
			stopSpeaking()
		}
	}()
	var TTSLoopAnimation string
	var TTSGetinAnimation string
	if isKG {
		TTSLoopAnimation = "anim_knowledgegraph_answer_01"
		TTSGetinAnimation = "anim_knowledgegraph_searching_getout_01"
	} else {
		TTSLoopAnimation = "anim_tts_loop_02"
		TTSGetinAnimation = "anim_getin_tts_01"
	}

	for range start {
		if isKG {
			stopSearching()
		} else {
			time.Sleep(time.Millisecond * 300)
		}
		robot.Conn.PlayAnimation(
			ctx,
			&vectorpb.PlayAnimationRequest{
				Animation: &vectorpb.Animation{
					Name: TTSGetinAnimation,
				},
				Loops: 1,
			},
		)
		stopTTSLoop := func() {}
		if !vars.Config().Knowledge.CommandsEnable {
			stopTTSLoop = loopAnimation(ctx, robot, TTSLoopAnimation, 0)
		}
		var spoken []string
		for ok && speakCtx.Err() == nil {
			logger.Println(sentence)
			spoken = append(spoken, sentence)
			nChat[len(nChat)-1].Content = strings.Join(spoken, " ")
			if PerformActions(speakCtx, nChat, GetActionsFromString(sentence), robot) {
				break
			}
			select {
			case sentence, ok = <-sentences:
			case <-speakCtx.Done():
			}
		}
		stopTTSLoop()
		time.Sleep(time.Millisecond * 100)
		stopSpeaking()
		signalStop(stop)
	}
	return "", nil
}

func KGSim(esn string, textToSay string) error {
	robot, err := botconn.Get(esn)
	if err != nil {
		return err
	}
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		start := make(chan bool)
		stop := make(chan bool, 1)
		BControl(robot, ctx, start, stop)
		for range start {
			time.Sleep(time.Millisecond * 300)
			robot.Conn.PlayAnimation(
				ctx,
				&vectorpb.PlayAnimationRequest{
					Animation: &vectorpb.Animation{
						Name: "anim_getin_tts_01",
					},
					Loops: 1,
				},
			)
			stopTTSLoop := loopAnimation(ctx, robot, "anim_tts_loop_02", 0)
			textToSaySplit := strings.Split(textToSay, ". ")
			for _, str := range textToSaySplit {
				_, err := robot.Conn.SayText(
					ctx,
					&vectorpb.SayTextRequest{
						Text:           str + ".",
						UseVectorVoice: true,
						DurationScalar: 1.0,
					},
				)
				if err != nil {
					logger.Println("KG SayText error: " + err.Error())
					break
				}
			}
			stopTTSLoop()
			time.Sleep(time.Millisecond * 100)
			signalStop(stop)
		}
	}()
	return nil
}
