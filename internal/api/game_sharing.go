package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/gameshare"
	"github.com/gofiber/fiber/v2"
)

func (n gameShareService) control(ctx context.Context, update *gameshare.Update) (gameshare.Status, error) {
	client := http.Client{
		Timeout: 18 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", n.socket)
		}},
	}
	method := http.MethodGet
	var body io.Reader
	if update != nil {
		method = http.MethodPost
		data, err := json.Marshal(update)
		if err != nil {
			return gameshare.Status{}, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+n.route, body)
	if err != nil {
		return gameshare.Status{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		if update == nil {
			opts := gameshare.MiSTerDefaults()
			if n.route == gameshare.ROMSharePath {
				opts = gameshare.ROMShareDefaults()
			}
			return gameshare.Status{Options: opts}, nil
		}
		return gameshare.Status{}, errors.New("Game sharing requires Tater Tube Server in Docker")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 320))
		return gameshare.Status{}, errors.New(strings.TrimSpace(string(raw)))
	}
	var status gameshare.Status
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&status) != nil || status.Validate() != nil {
		return gameshare.Status{}, errors.New("Cannot read game sharing settings")
	}
	return status, nil
}

type gameShareService struct {
	socket string
	route  string
}

func (n gameShareService) settings(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	var change *gameshare.Update
	if c.Method() == http.MethodPost {
		// Workspace login is optional on a private LAN. Never accept a
		// cross-origin browser request to enable a new network service.
		if origin := c.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, string(c.Context().Host())) {
				return RespondForbidden(c, "Open game sharing from the server dashboard", "")
			}
		}
		change = new(gameshare.Update)
		if len(c.Body()) > 4096 || !c.Is("json") || json.Unmarshal(c.Body(), change) != nil {
			return RespondBadRequest(c, "Invalid game sharing settings", "")
		}
		if !change.Enabled {
			change.Password = ""
		}
		if err := change.Validate(); err != nil {
			return RespondBadRequest(c, err.Error(), "")
		}
	}
	status, err := n.control(c.UserContext(), change)
	if err != nil {
		return RespondBadRequest(c, err.Error(), "")
	}
	return RespondSuccess(c, status)
}
