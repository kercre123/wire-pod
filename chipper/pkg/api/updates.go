package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

const (
	latestReleaseURL = "https://api.github.com/repos/kercre123/WirePod/releases/latest"
	commitsURL       = "https://api.github.com/repos/kercre123/wire-pod/commits"
)

var githubClient = &http.Client{Timeout: 15 * time.Second}

type Updates struct {
	FromSource       bool   `json:"from_source"`
	InstalledVersion string `json:"installed_version"`
	InstalledCommit  string `json:"installed_commit"`
	LatestVersion    string `json:"latest_version"`
	LatestCommit     string `json:"latest_commit"`
	Available        bool   `json:"available"`
}

func getUpdates(r *http.Request) (any, error) {
	updates, err := CheckForUpdates()
	if err != nil {
		return nil, &Error{http.StatusBadGateway, "github_error", err.Error()}
	}
	return updates, nil
}

func CheckForUpdates() (Updates, error) {
	version, err := latestReleaseTag()
	if err != nil {
		return Updates{}, errors.New("error communicating with github (ver): " + err.Error())
	}
	commit, err := latestCommit()
	if err != nil {
		return Updates{}, errors.New("error communicating with github (commit): " + err.Error())
	}
	updates := Updates{
		InstalledVersion: installedVersion(),
		InstalledCommit:  vars.CommitSHA,
		LatestVersion:    version,
		LatestCommit:     commit,
	}
	updates.FromSource = updates.InstalledVersion == ""
	if updates.FromSource {
		updates.Available = updates.InstalledCommit != updates.LatestCommit
	} else {
		updates.Available = updates.InstalledVersion != updates.LatestVersion
	}
	return updates, nil
}

func getFromGitHub(url string, value any) error {
	resp, err := githubClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(value)
}

func latestReleaseTag() (string, error) {
	var release struct {
		TagName string `json:"tag_name"`
	}
	err := getFromGitHub(latestReleaseURL, &release)
	return strings.TrimSpace(release.TagName), err
}

func latestCommit() (string, error) {
	var commits []struct {
		SHA string `json:"sha"`
	}
	if err := getFromGitHub(commitsURL, &commits); err != nil {
		return "", err
	}
	if len(commits) == 0 || len(commits[0].SHA) < 7 {
		return "", errors.New("no commits found")
	}
	return commits[0].SHA[:7], nil
}
