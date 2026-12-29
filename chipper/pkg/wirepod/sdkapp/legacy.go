package sdkapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

type legacyAction func(robot *Robot, r *http.Request) (string, error)

var legacyActions = map[string]legacyAction{
	"conn_test": func(robot *Robot, r *http.Request) (string, error) {
		return "success", nil
	},
	"alexa_sign_in": func(robot *Robot, r *http.Request) (string, error) {
		return "success", robot.SetAlexa(true)
	},
	"alexa_sign_out": func(robot *Robot, r *http.Request) (string, error) {
		return "success", robot.SetAlexa(false)
	},
	"cloud_intent": func(robot *Robot, r *http.Request) (string, error) {
		return "done", robot.SendIntent(r.FormValue("intent"), "")
	},
	"eye_color": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setPresetEyeColor(robot, r.FormValue("color"))
	},
	"custom_eye_color": func(robot *Robot, r *http.Request) (string, error) {
		hue := r.FormValue("hue")
		sat := r.FormValue("sat")
		return hue + sat, setCustomEyeColor(robot, hue, sat)
	},
	"volume": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKintbool(robot, "master_volume", r.FormValue("volume"))
	},
	"locale": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKstring(robot, "locale", r.FormValue("locale"))
	},
	"location": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKstring(robot, "default_location", r.FormValue("location"))
	},
	"timezone": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKstring(robot, "time_zone", r.FormValue("timezone"))
	},
	"time_format_12": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKintbool(robot, "clock_24_hour", "false")
	},
	"time_format_24": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKintbool(robot, "clock_24_hour", "true")
	},
	"temp_c": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKintbool(robot, "temp_is_fahrenheit", "false")
	},
	"temp_f": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKintbool(robot, "temp_is_fahrenheit", "true")
	},
	"button_hey_vector": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKintbool(robot, "button_wakeword", "0")
	},
	"button_alexa": func(robot *Robot, r *http.Request) (string, error) {
		return "done", setSettingSDKintbool(robot, "button_wakeword", "1")
	},
	"get_sdk_settings": func(robot *Robot, r *http.Request) (string, error) {
		settings, err := robot.Settings()
		return string(settings), err
	},
	"get_robot_stats": func(robot *Robot, r *http.Request) (string, error) {
		stats, err := robot.Stats()
		return string(stats), err
	},
	"get_battery": func(robot *Robot, r *http.Request) (string, error) {
		return legacyJSON(robot.Battery())
	},
	"play_sound": legacyPlaySound,
	"assume_behavior_control": func(robot *Robot, r *http.Request) (string, error) {
		assumeBehaviorControl(robot, r.FormValue("priority"))
		return "success", nil
	},
	"release_behavior_control": func(robot *Robot, r *http.Request) (string, error) {
		return "success", robot.ReleaseControl()
	},
	"say_text": func(robot *Robot, r *http.Request) (string, error) {
		text := r.FormValue("text")
		if len([]rune(text)) >= 600 {
			return "", errors.New("text is too long")
		}
		return "success", robot.Say(text)
	},
	"move_wheels": func(robot *Robot, r *http.Request) (string, error) {
		return "", robot.changeMotion(func(motion *Motion) {
			motion.Left = legacySpeed(r, "lw")
			motion.Right = legacySpeed(r, "rw")
		})
	},
	"move_lift": func(robot *Robot, r *http.Request) (string, error) {
		return "", robot.changeMotion(func(motion *Motion) {
			motion.Lift = legacySpeed(r, "speed")
		})
	},
	"move_head": func(robot *Robot, r *http.Request) (string, error) {
		return "", robot.changeMotion(func(motion *Motion) {
			motion.Head = legacySpeed(r, "speed")
		})
	},
	"get_faces": func(robot *Robot, r *http.Request) (string, error) {
		return legacyJSON(robot.Faces())
	},
	"rename_face": func(robot *Robot, r *http.Request) (string, error) {
		id, err := strconv.Atoi(r.FormValue("id"))
		if err != nil {
			return "", err
		}
		return "success", robot.RenameFace(int32(id), r.FormValue("oldname"), r.FormValue("newname"))
	},
	"delete_face": func(robot *Robot, r *http.Request) (string, error) {
		id, err := strconv.Atoi(r.FormValue("id"))
		if err != nil {
			return "", err
		}
		return "success", robot.DeleteFace(int32(id))
	},
	"add_face": func(robot *Robot, r *http.Request) (string, error) {
		return "success", robot.SendIntent("intent_meet_victor", r.FormValue("name"))
	},
	"mirror_mode": func(robot *Robot, r *http.Request) (string, error) {
		return "success", robot.SetMirrorMode(r.FormValue("enable") == "true")
	},
	"begin_event_stream": func(robot *Robot, r *http.Request) (string, error) {
		robot.setLegacyStim(true)
		return "done", nil
	},
	"stop_event_stream": func(robot *Robot, r *http.Request) (string, error) {
		robot.setLegacyStim(false)
		return "done", nil
	},
	"get_stim_status": func(robot *Robot, r *http.Request) (string, error) {
		if !robot.StimRunning() {
			return "", errors.New("must start event stream")
		}
		return fmt.Sprint(robot.StimState()), nil
	},
	"begin_cam_stream": func(robot *Robot, r *http.Request) (string, error) {
		return "done", nil
	},
	"stop_cam_stream": func(robot *Robot, r *http.Request) (string, error) {
		return "done", nil
	},
	"get_image_ids": func(robot *Robot, r *http.Request) (string, error) {
		return legacyJSON(robot.Photos())
	},
	"get_image": func(robot *Robot, r *http.Request) (string, error) {
		id, err := strconv.Atoi(r.FormValue("id"))
		if err != nil {
			return "", err
		}
		photo, err := robot.Photo(uint32(id))
		return string(photo), err
	},
	"get_image_thumb": func(robot *Robot, r *http.Request) (string, error) {
		id, err := strconv.Atoi(r.FormValue("id"))
		if err != nil {
			return "", err
		}
		photo, err := robot.Thumbnail(uint32(id))
		return string(photo), err
	},
	"delete_image": func(robot *Robot, r *http.Request) (string, error) {
		id, err := strconv.Atoi(r.FormValue("id"))
		if err != nil {
			return "", err
		}
		return "done", robot.DeletePhoto(uint32(id))
	},
	"print_robot_info": func(robot *Robot, r *http.Request) (string, error) {
		return robot.ESN + " " + robot.Target, nil
	},
	"disconnect": func(robot *Robot, r *http.Request) (string, error) {
		Disconnect(robot)
		return "done", nil
	},
}

func legacyJSON(value any, err error) (string, error) {
	if err != nil {
		return "", err
	}
	text, err := json.Marshal(value)
	return string(text), err
}

func legacySpeed(r *http.Request, name string) float32 {
	speed, _ := strconv.Atoi(r.FormValue(name))
	return float32(speed)
}

func legacyPlaySound(robot *Robot, r *http.Request) (string, error) {
	file, _, err := r.FormFile("sound")
	if err != nil {
		return "", err
	}
	defer file.Close()
	audio, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	return "", robot.PlayAudio(audio)
}

func SdkapiHandler(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api-sdk/")
	switch name {
	case "get_sdk_info":
		sdkInfoHandler(w)
		return
	case "get_active_bots":
		activeBotsHandler(w)
		return
	case "set_bot_name":
		setBotNameHandler(w, r)
		return
	}
	robot, err := getRobot(r.FormValue("serial"))
	if err != nil {
		fmt.Fprint(w, "error: "+err.Error())
		return
	}
	if name == "trigger_wake_word" {
		if err := robot.PressWakeButton(); err != nil {
			http.Error(w, "Failed to trigger wake word: "+err.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, "success")
		return
	}
	action, ok := legacyActions[name]
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	text, err := action(robot, r)
	if err != nil {
		fmt.Fprint(w, "error: "+err.Error())
		return
	}
	fmt.Fprint(w, text)
}

func sdkInfoHandler(w http.ResponseWriter) {
	botInfo := vars.GetBotInfo()
	if len(botInfo.Robots) == 0 {
		http.Error(w, "no bots are authenticated", http.StatusInternalServerError)
		return
	}
	text, err := legacyJSON(botInfo, nil)
	if err != nil {
		fmt.Fprint(w, "error marshaling json")
		return
	}
	fmt.Fprint(w, text)
}
