package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
)

// maxImageBytes caps one graph image.
const maxImageBytes = 16 << 20

// ErrNoFrontendLogin: graph images need a frontend login, the API token is not enough.
var ErrNoFrontendLogin error = textError("Zabbix frontend did not return an image: graphs need a frontend login, the API token is not enough. " +
	"Set frontend_username and frontend_password_file under [zabbix.<name>]")

// frontend is a web frontend session, one per client and process. The password and the
// session cookie stay in here: they are never returned, logged or put into an error.
type frontend struct {
	mu       sync.Mutex
	username string
	password string
	jar      http.CookieJar
	loggedIn bool
}

// SetFrontendLogin sets the user the web frontend is logged in with.
func (c *Client) SetFrontendLogin(username, password string) {
	c.frontend.mu.Lock()
	defer c.frontend.mu.Unlock()
	c.frontend.username, c.frontend.password, c.frontend.loggedIn = username, password, false
	c.frontend.jar, _ = cookiejar.New(nil)
}

// base is the frontend URL with a trailing slash, from the API endpoint.
func (c *Client) base() string {
	b := strings.TrimSuffix(c.endpoint, "api_jsonrpc.php")
	if !strings.HasSuffix(b, "/") {
		b += "/"
	}
	return b
}

// webClient shares the API client's transport and timeout, keeps the session cookie, and
// does not follow redirects: a redirect is how the frontend answers both a login and an
// expired session.
func (c *Client) webClient() *http.Client {
	return &http.Client{
		Transport: c.http.Transport,
		Timeout:   c.http.Timeout,
		Jar:       c.frontend.jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (c *Client) login(ctx context.Context) error {
	form := url.Values{"name": {c.frontend.username}, "password": {c.frontend.password}, "autologin": {"1"}, "enter": {"Sign in"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"index.php", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.webClient().Do(req)
	if err != nil {
		return fmt.Errorf("login to the Zabbix frontend: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	u, _ := url.Parse(c.base())
	for _, ck := range c.frontend.jar.Cookies(u) {
		// zbx_session from Zabbix 5.4, zbx_sessionid before.
		if (ck.Name == "zbx_session" || ck.Name == "zbx_sessionid") && resp.StatusCode == http.StatusFound {
			c.frontend.loggedIn = true
			return nil
		}
	}
	return textErrorf("Zabbix frontend login of user %q failed (HTTP %d): check frontend_username and frontend_password_file", c.frontend.username, resp.StatusCode)
}

// Image GETs a frontend page that draws an image (chart2.php, chart.php) and returns the PNG.
// It logs in once per process and again when the session has expired.
func (c *Client) Image(ctx context.Context, page string, query url.Values) ([]byte, error) {
	c.frontend.mu.Lock()
	defer c.frontend.mu.Unlock()
	if c.frontend.username == "" {
		return nil, ErrNoFrontendLogin
	}
	for attempt := 0; attempt < 2; attempt++ {
		if !c.frontend.loggedIn {
			if err := c.login(ctx); err != nil {
				return nil, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+page+"?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.webClient().Do(req)
		if err != nil {
			return nil, fmt.Errorf("request to the Zabbix frontend: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") && len(body) <= maxImageBytes {
			return body, nil
		}
		c.frontend.loggedIn = false // expired or refused: log in once more
	}
	return nil, textErrorf("Zabbix frontend did not return an image for %s: the graph ID may be wrong, or the frontend user may not see it", page)
}

// textError keeps texts that start with the product name ("Zabbix ...") as they are: the copied
// skills match them word for word.
type textError string

func (e textError) Error() string { return string(e) }

func textErrorf(format string, a ...any) error { return textError(fmt.Sprintf(format, a...)) }
