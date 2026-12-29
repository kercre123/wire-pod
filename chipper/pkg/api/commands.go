package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/kercre123/wire-pod/chipper/pkg/scripting"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

type Command struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Phrases     []string     `json:"phrases"`
	Intent      string       `json:"intent"`
	Parameter   CommandParam `json:"parameter"`
	Program     string       `json:"program"`
	Arguments   []string     `json:"arguments"`
	Lua         string       `json:"lua"`
}

type CommandParam struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func commandFromIntent(intent vars.CustomIntent) Command {
	return Command{
		ID:          intent.ID,
		Name:        intent.Name,
		Description: intent.Description,
		Phrases:     cleanList(intent.Utterances),
		Intent:      intent.Intent,
		Parameter:   CommandParam{Name: intent.Params.ParamName, Value: intent.Params.ParamValue},
		Program:     intent.Exec,
		Arguments:   cleanList(intent.ExecArgs),
		Lua:         intent.LuaScript,
	}
}

func intentFromCommand(command Command) vars.CustomIntent {
	intent := vars.CustomIntent{
		Name:        command.Name,
		Description: command.Description,
		Utterances:  command.Phrases,
		Intent:      command.Intent,
		Exec:        command.Program,
		ExecArgs:    command.Arguments,
		LuaScript:   command.Lua,
	}
	intent.Params.ParamName = command.Parameter.Name
	intent.Params.ParamValue = command.Parameter.Value
	return intent
}

func cleanList(list []string) []string {
	cleaned := []string{}
	for _, item := range list {
		if item = strings.TrimSpace(item); item != "" {
			cleaned = append(cleaned, item)
		}
	}
	return cleaned
}

func readCommand(r *http.Request) (Command, error) {
	var command Command
	if err := readJSON(r, &command); err != nil {
		return command, err
	}
	command.Name = strings.TrimSpace(command.Name)
	command.Description = strings.TrimSpace(command.Description)
	command.Phrases = cleanList(command.Phrases)
	command.Arguments = cleanList(command.Arguments)
	command.Lua = strings.TrimSpace(command.Lua)
	if command.Name == "" || command.Description == "" || command.Intent == "" || len(command.Phrases) == 0 {
		return command, badRequest("missing_field", "a command needs a name, a description, a phrase and an intent")
	}
	if command.Lua != "" {
		if err := scripting.ValidateLuaScript(command.Lua); err != nil {
			return command, badRequest("invalid_lua", "the Lua script has an error: "+err.Error())
		}
	}
	return command, nil
}

func commandError(err error) error {
	if errors.Is(err, vars.ErrNoSuchIntent) {
		return notFound("command_not_found", "this command doesn't exist anymore")
	}
	return err
}

func listCommands(r *http.Request) (any, error) {
	commands := []Command{}
	for _, intent := range vars.GetCustomIntents() {
		if !intent.IsSystemIntent {
			commands = append(commands, commandFromIntent(intent))
		}
	}
	return commands, nil
}

func addCommand(r *http.Request) (any, error) {
	command, err := readCommand(r)
	if err != nil {
		return nil, err
	}
	intent, err := vars.AddCustomIntent(intentFromCommand(command))
	if err != nil {
		return nil, err
	}
	return commandFromIntent(intent), nil
}

func replaceCommand(r *http.Request) (any, error) {
	command, err := readCommand(r)
	if err != nil {
		return nil, err
	}
	command.ID = r.PathValue("id")
	if err := vars.ReplaceCustomIntent(command.ID, intentFromCommand(command)); err != nil {
		return nil, commandError(err)
	}
	return command, nil
}

func deleteCommand(r *http.Request) (any, error) {
	return nil, commandError(vars.DeleteCustomIntent(r.PathValue("id")))
}
