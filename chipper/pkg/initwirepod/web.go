package initwirepod

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	botsetup "github.com/kercre123/wire-pod/chipper/pkg/wirepod/setup"
)

// cant be part of config-ws, otherwise import cycle

func useEscapePod() {
	vars.UpdateConfig(func(c *vars.APIConfig) {
		c.Server.EPConfig = true
		c.Server.Port = "443"
		c.PastInitialSetup = true
	})
	botsetup.CreateServerConfig()
	vars.WriteConfigToDisk()
	RestartServer()
}

func useIP(port int) error {
	vars.UpdateConfig(func(c *vars.APIConfig) {
		c.Server.EPConfig = false
		c.Server.Port = strconv.Itoa(port)
	})
	err := botsetup.CreateCertCombo()
	botsetup.CreateServerConfig()
	if err != nil {
		logger.Println(err)
		return err
	}
	vars.UpdateConfig(func(c *vars.APIConfig) {
		c.PastInitialSetup = true
	})
	vars.WriteConfigToDisk()
	RestartServer()
	return nil
}

func ChipperHTTPApi(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api-chipper/restart":
		RestartServer()
		fmt.Fprint(w, "done")
	case "/api-chipper/use_ip":
		if r.FormValue("port") == "" {
			fmt.Fprint(w, "error: must have port")
			return
		}
		port, err := strconv.Atoi(r.FormValue("port"))
		if err != nil {
			fmt.Fprint(w, "error: port is invalid")
			return
		}
		if err := useIP(port); err != nil {
			fmt.Fprint(w, "error: "+err.Error())
			return
		}
		fmt.Fprint(w, "done")
	case "/api-chipper/use_ep":
		useEscapePod()
		fmt.Fprint(w, "done")
	}
}
