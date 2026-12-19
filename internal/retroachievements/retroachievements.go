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
	"time"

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
	UserAgent string        // "Armcade/<version> (+https://armcade.dev)"
	Timeout   time.Duration // bounds each request, its answer read, when not zero; past it, download_failed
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

// send posts form to dorequest.php and returns the HTTP status and the body, read up to 4 MiB. No answer is
// download_failed, as is one past c.Timeout; a cancelled context is cancelled.
func (c Client) send(ctx context.Context, form url.Values) (int, []byte, error) {
	endpoint := c.URL + "/dorequest.php"
	rctx := ctx
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", c.UserAgent)
	res, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, errs.New(errs.CodeCancelled, nil, "cancelled")
		}
		return 0, nil, errs.New(errs.CodeDownloadFailed, errs.Params{"url": endpoint},
			"cannot reach RetroAchievements: "+err.Error())
	}
	defer func() { _ = res.Body.Close() }() // read only
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(maxAnswer)+1))
	if err != nil && ctx.Err() != nil {
		return 0, nil, errs.New(errs.CodeCancelled, nil, "cancelled")
	}
	if len(data) > maxAnswer {
		return 0, nil, errs.New(errs.CodeDownloadFailed, errs.Params{"url": endpoint},
			fmt.Sprintf("RetroAchievements answered more than %d MiB", maxAnswer>>20))
	}
	return res.StatusCode, data, err
}

// maxAnswer bounds what is read of an answer. A game's achievements carry each one's logic: Mario Kart Wii's 202 take
// over 4 MiB.
var maxAnswer = 32 << 20

// post posts form and decodes the answer into out. HTTP 401 and 403 are auth_failed, as is an HTTP 200 with
// "Success": false whose Code, Error or Status refuses the credentials, whatever the rest of the body; an
// unparseable body or any other "Success": false is download_failed.
func (c Client) post(ctx context.Context, form url.Values, out any) error {
	status, data, err := c.send(ctx, form)
	if errs.CodeOf(err) != "" {
		return err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return errs.New(errs.CodeAuthFailed, errs.Params{"service": "retroachievements"},
			fmt.Sprintf("RetroAchievements refused the account (HTTP %d)", status))
	}
	var ok struct {
		Success bool   `json:"Success"`
		Code    string `json:"Code"`
		Error   string `json:"Error"`
		Status  any    `json:"Status"`
	}
	if err == nil && status == http.StatusOK {
		err = json.Unmarshal(data, &ok)
		if err == nil && !ok.Success && refusedCredentials(ok.Code, ok.Error, ok.Status) {
			return errs.New(errs.CodeAuthFailed, errs.Params{"service": "retroachievements"},
				"RetroAchievements refused the account")
		}
		if err == nil && ok.Success {
			err = json.Unmarshal(data, out)
		}
	}
	if err != nil || status != http.StatusOK || !ok.Success {
		return errs.New(errs.CodeDownloadFailed, errs.Params{"url": c.URL + "/dorequest.php", "status": status},
			fmt.Sprintf("unexpected answer from RetroAchievements (HTTP %d)", status))
	}
	return nil
}

// refusedCredentials tells a refused token answered with HTTP 200: code "invalid_credentials", or "credentials" in
// the error or status text.
func refusedCredentials(code, message string, status any) bool {
	if code == "invalid_credentials" {
		return true
	}
	text, _ := status.(string)
	return strings.Contains(strings.ToLower(message), "credentials") || strings.Contains(strings.ToLower(text), "credentials")
}

// login posts form to dorequest.php. A refused sign-in is auth_failed; no answer, or an unexpected one,
// download_failed.
func (c Client) login(ctx context.Context, form url.Values) (Account, Profile, error) {
	status, data, err := c.send(ctx, form)
	if errs.CodeOf(err) != "" {
		return Account{}, Profile{}, err
	}
	var body struct {
		Success       bool   `json:"Success"`
		User          string `json:"User"`
		Token         string `json:"Token"`
		Score         int    `json:"Score"`
		SoftcoreScore int    `json:"SoftcoreScore"`
		Error         string `json:"Error"`
	}
	if err == nil {
		err = json.Unmarshal(data, &body)
	}
	switch {
	case err == nil && !body.Success && (status == http.StatusUnauthorized ||
		status == http.StatusForbidden || status == http.StatusOK):
		return Account{}, Profile{}, errs.New(errs.CodeAuthFailed, errs.Params{"service": "retroachievements"},
			"RetroAchievements refused the sign-in: "+body.Error)
	case err != nil || status != http.StatusOK || body.Token == "" || body.User == "":
		return Account{}, Profile{}, errs.New(errs.CodeDownloadFailed,
			errs.Params{"url": c.URL + "/dorequest.php", "status": status},
			fmt.Sprintf("unexpected answer from RetroAchievements (HTTP %d)", status))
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
