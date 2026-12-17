// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/google/uuid"

	"go.mau.fi/whatsmeow/types"
)

const (
	queryGetOwnUsername    = "25347099718279209"
	queryCheckUsername     = "26122779627399568"
	mutationSetUsername    = "25757341163897635"
	mutationSetUsernamePIN = "9749436995157074"
)

var (
	// ErrUsernameNotAvailable is returned by SetUsername if the username is taken or not allowed.
	ErrUsernameNotAvailable = errors.New("username is not available")
	// ErrUsernameSetOverLimit is returned by SetUsername if the username was changed too many times.
	ErrUsernameSetOverLimit = errors.New("username was changed too many times")
	// ErrUsernameChangeBlocked is returned by SetUsername if the account isn't allowed to change its username.
	ErrUsernameChangeBlocked = errors.New("username change is blocked")
)

var ownUsernameErrorCodes = map[int]error{
	40601: ErrUsernameNotAvailable,
	40602: ErrUsernameSetOverLimit,
	40603: ErrUsernameChangeBlocked,
}

// usernamePINRegex is the default value of WhatsApp's username_key_regex config.
var usernamePINRegex = regexp.MustCompile(`^([0-9]{4}|[A-Z0-9]{6})$`)

const usernameMexSuccess = "SUCCESS"

func (cli *Client) sendUsernameMexIQ(ctx context.Context, queryID string, variables map[string]any) (json.RawMessage, error) {
	data, err := cli.sendMexIQ(ctx, queryID, variables)
	var gqlErr types.GraphQLError
	if errors.As(err, &gqlErr) {
		if known, ok := ownUsernameErrorCodes[gqlErr.Extensions.ErrorCode]; ok {
			err = fmt.Errorf("%w: %w", known, err)
		}
	}
	return data, err
}

// NewUsernameSessionID returns a session ID for CheckUsernameAvailability and SetUsername.
// WhatsApp clients use one session ID for all the checks and the final set of one username change.
func NewUsernameSessionID() string {
	return uuid.NewString()
}

type respGetOwnUsername struct {
	Get *struct {
		Info *types.OwnUsernameInfo `json:"username_info"`
	} `json:"xwa2_username_get"`
}

// GetOwnUsername gets the current user's username, username state and username key (PIN).
//
// If the user doesn't have a username, the returned struct is empty.
func (cli *Client) GetOwnUsername(ctx context.Context) (*types.OwnUsernameInfo, error) {
	data, err := cli.sendUsernameMexIQ(ctx, queryGetOwnUsername, map[string]any{})
	var gqlErr types.GraphQLError
	if errors.Is(err, ErrIQNotFound) || (errors.As(err, &gqlErr) && gqlErr.Extensions.ErrorCode == 404) {
		return &types.OwnUsernameInfo{}, nil
	} else if err != nil {
		return nil, err
	}
	var resp respGetOwnUsername
	if err = json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse username response: %w", err)
	} else if resp.Get == nil || resp.Get.Info == nil {
		return &types.OwnUsernameInfo{}, nil
	}
	return resp.Get.Info, nil
}

type respCheckUsername struct {
	Check *struct {
		Result      string   `json:"result"`
		Suggestions []string `json:"suggestions"`
	} `json:"xwa2_username_check"`
}

// CheckUsernameAvailability checks whether the current user can claim the given username.
// If not, the server may suggest similar usernames.
//
// The session ID should come from NewUsernameSessionID and be passed to SetUsername too.
// If it's empty, a new one is generated.
func (cli *Client) CheckUsernameAvailability(ctx context.Context, username, sessionID string) (*types.UsernameAvailability, error) {
	if sessionID == "" {
		sessionID = NewUsernameSessionID()
	}
	data, err := cli.sendUsernameMexIQ(ctx, queryCheckUsername, map[string]any{
		"input":      username,
		"session_id": sessionID,
		"source":     "USER_INPUT",
	})
	if err != nil {
		return nil, err
	}
	var resp respCheckUsername
	if err = json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse username check response: %w", err)
	} else if resp.Check == nil {
		return nil, &ElementMissingError{Tag: "xwa2_username_check", In: "username check response"}
	}
	return &types.UsernameAvailability{
		Available:   resp.Check.Result == usernameMexSuccess,
		Suggestions: resp.Check.Suggestions,
	}, nil
}

func checkUsernameMexResult(data json.RawMessage, field string) error {
	var resp map[string]*struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return fmt.Errorf("failed to parse %s response: %w", field, err)
	} else if resp[field] == nil {
		return &ElementMissingError{Tag: field, In: "username response"}
	} else if resp[field].Result != usernameMexSuccess {
		return fmt.Errorf("%s returned %q", field, resp[field].Result)
	}
	return nil
}

// SetUsername sets the current user's username. An empty username removes it.
//
// The session ID should be the one used for CheckUsernameAvailability. If it's empty, a new one is generated.
// If the account has a reserved username, SetUsername claims it as reserved, like WhatsApp clients do.
func (cli *Client) SetUsername(ctx context.Context, username, sessionID string) error {
	variables := map[string]any{}
	if username != "" {
		current, err := cli.GetOwnUsername(ctx)
		if err != nil {
			return fmt.Errorf("failed to get current username state: %w", err)
		}
		if sessionID == "" {
			sessionID = NewUsernameSessionID()
		}
		variables = map[string]any{
			"input":      username,
			"reserved":   current.State == types.UsernameStateReserved,
			"session_id": sessionID,
			"source":     "USER_INPUT",
		}
	}
	data, err := cli.sendUsernameMexIQ(ctx, mutationSetUsername, variables)
	if err != nil {
		return err
	}
	return checkUsernameMexResult(data, "xwa2_username_set")
}

// SetUsernamePIN sets the username key (PIN) that others need to find the current user by username.
// An empty PIN removes it.
func (cli *Client) SetUsernamePIN(ctx context.Context, pin string) error {
	variables := map[string]any{}
	if pin != "" {
		if !usernamePINRegex.MatchString(pin) {
			return fmt.Errorf("username key must be 4 digits or 6 uppercase letters and digits")
		}
		variables["pin"] = pin
	}
	data, err := cli.sendUsernameMexIQ(ctx, mutationSetUsernamePIN, variables)
	if err != nil {
		return err
	}
	return checkUsernameMexResult(data, "xwa2_username_pin_set")
}
