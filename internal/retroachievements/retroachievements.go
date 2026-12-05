// Package retroachievements signs in to RetroAchievements (https://retroachievements.org) and keeps the account armcade
// writes into emulators: the user and its login token, which belongs to the account, not to a client, and does not
// rotate. The password is sent once and never stored. It knows nothing of emulators.
package retroachievements

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/state"
)

// URL is RetroAchievements' server.
const URL = "https://retroachievements.org"

// Account is a signed-in user: what emulators sign in with.
type Account struct {
	User  string `json:"user"`
	Token string `json:"token"`
}

// Profile is what a sign-in returns about the user.
type Profile struct {
	User          string `json:"user"`
	Score         int    `json:"score"`
	SoftcoreScore int    `json:"softcore_score"`
}

// Client talks to RetroAchievements' client API (dorequest.php), as emulators do.
type Client struct {
	URL       string // URL, or a test server
	HTTP      *http.Client
	UserAgent string // "Armcade/<version> (+https://armcade.dev)"
}

// Login signs in with user and password and returns the account's token.
func (c Client) Login(ctx context.Context, user, password string) (Account, Profile, error) {
	return c.login(ctx, url.Values{"r": {"login2"}, "u": {user}, "p": {password}})
}

// Check signs in with a's token, to tell that it is still valid and read the user's scores.
func (c Client) Check(ctx context.Context, a Account) (Profile, error) {
	_, p, err := c.login(ctx, url.Values{"r": {"login2"}, "u": {a.User}, "t": {a.Token}})
	return p, err
}

// login posts form to dorequest.php. A refused sign-in is auth_failed; no answer, or an unexpected one,
// download_failed.
func (c Client) login(ctx context.Context, form url.Values) (Account, Profile, error) {
	endpoint := c.URL + "/dorequest.php"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Account{}, Profile{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", c.UserAgent)
	res, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Account{}, Profile{}, errs.New(errs.CodeCancelled, nil, "cancelled")
		}
		return Account{}, Profile{}, errs.New(errs.CodeDownloadFailed, errs.Params{"url": endpoint},
			"cannot reach RetroAchievements: "+err.Error())
	}
	defer func() { _ = res.Body.Close() }() // read only
	var body struct {
		Success       bool   `json:"Success"`
		User          string `json:"User"`
		Token         string `json:"Token"`
		Score         int    `json:"Score"`
		SoftcoreScore int    `json:"SoftcoreScore"`
		Error         string `json:"Error"`
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err == nil {
		err = json.Unmarshal(data, &body)
	}
	switch {
	case err == nil && !body.Success && (res.StatusCode == http.StatusUnauthorized ||
		res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusOK):
		return Account{}, Profile{}, errs.New(errs.CodeAuthFailed, errs.Params{"service": "retroachievements"},
			"RetroAchievements refused the sign-in: "+body.Error)
	case err != nil || res.StatusCode != http.StatusOK || body.Token == "" || body.User == "":
		return Account{}, Profile{}, errs.New(errs.CodeDownloadFailed, errs.Params{"url": endpoint, "status": res.StatusCode},
			fmt.Sprintf("unexpected answer from RetroAchievements (HTTP %d)", res.StatusCode))
	}
	return Account{User: body.User, Token: body.Token},
		Profile{User: body.User, Score: body.Score, SoftcoreScore: body.SoftcoreScore}, nil
}

// secrets is armcade's secrets file: plain text, readable by the user only.
type secrets struct {
	RetroAchievements *Account `json:"retroachievements,omitempty"`
}

// Load returns the account kept at path (armcade's secrets.json); ok is false when there is none.
func Load(path string) (Account, bool, error) {
	var s secrets
	found, err := state.Read(path, &s)
	if err != nil || !found || s.RetroAchievements == nil {
		return Account{}, false, err
	}
	return *s.RetroAchievements, true, nil
}

// Save keeps a at path, mode 0600.
func Save(path string, a Account) error {
	return state.Write(path, secrets{RetroAchievements: &a}, 0o600)
}

// Remove forgets the account kept at path, if any.
func Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
