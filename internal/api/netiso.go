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

	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/gofiber/fiber/v2"
)

func (n netISOService) control(ctx context.Context, update *netiso.Update) (netiso.Status, error) {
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
			return netiso.Status{}, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+n.route, body)
	if err != nil {
		return netiso.Status{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		if update == nil {
			opts := netiso.Defaults()
			switch n.route {
			case netiso.MiSTerPath:
				opts = netiso.MiSTerDefaults()
			case netiso.ConnectXPath:
				opts = netiso.ConnectXDefaults()
			case netiso.ROMSharePath:
				opts = netiso.ROMShareDefaults()
			}
			return netiso.Status{Options: opts}, nil
		}
		return netiso.Status{}, errors.New("Game sharing requires Tater Tube Server in Docker")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 320))
		return netiso.Status{}, errors.New(strings.TrimSpace(string(raw)))
	}
	var status netiso.Status
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&status) != nil || status.ValidateFor(n.route) != nil {
		return netiso.Status{}, errors.New("Cannot read game sharing settings")
	}
	return status, nil
}

type netISOService struct {
	socket string
	root   string
	route  string
}

func (n netISOService) settings(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	var change *netiso.Update
	if c.Method() == http.MethodPost {
		// Workspace login is optional on a private LAN. Never accept a
		// cross-origin browser request to enable a new network service.
		if origin := c.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, string(c.Context().Host())) {
				return RespondForbidden(c, "Open game sharing from the server dashboard", "")
			}
		}
		change = new(netiso.Update)
		if len(c.Body()) > 4096 || !c.Is("json") || json.Unmarshal(c.Body(), change) != nil {
			return RespondBadRequest(c, "Invalid game sharing settings", "")
		}
		if !change.Enabled {
			change.Password = ""
		}
		if err := change.ValidateFor(n.route); err != nil {
			return RespondBadRequest(c, err.Error(), "")
		}
	}
	status, err := n.control(c.UserContext(), change)
	if err != nil {
		return RespondBadRequest(c, err.Error(), "")
	}
	return RespondSuccess(c, status)
}

// A paired console only sees disc titles and share-relative launch paths.
// Its saved StellarOS network mapping supplies the actual SMB login.
func (n netISOService) player(s *Server) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "private, no-store")
		if _, _, ok := s.taterAuthorizedConfig(c); !ok {
			return nil
		}
		status, err := n.control(c.UserContext(), nil)
		if err != nil {
			return RespondServiceUnavailable(c, "Xbox sharing is unavailable", "")
		}
		if !status.Available || !status.Enabled {
			return c.SendStatus(fiber.StatusNoContent)
		}
		if !status.Folder || !status.Running {
			return RespondServiceUnavailable(c, "Check Xbox NetISO in Game Library", "")
		}
		root := n.root
		if status.Library {
			root = netiso.LibraryShareRoot(n.route)
		}
		lib, err := netiso.List(root)
		if err != nil {
			return RespondServiceUnavailable(c, "Cannot read the Xbox folder", "")
		}
		return RespondSuccess(c, lib)
	}
}
