// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package channels keeps the workspace channels of an account: the modality and connector keys
// (app, web, phone, ivr, ...) that skills and conversations name. The list is a catalog only; a skill or
// prompt version keeps its free-text channels and is not checked against it.
package channels

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
)

// Channel is one workspace channel.
type Channel struct {
	ID, ChannelKey, DisplayName, Description string
	SortOrder                                int32
	Enabled                                  bool
	Version                                  int32
	CreatedAt, UpdatedAt                     time.Time
}

// Spec is what a new channel is made of. The key never changes afterwards.
type Spec struct {
	ChannelKey, DisplayName, Description string
	SortOrder                            int32
	Enabled                              bool
}

// Update is what a change replaces: everything but the key.
type Update struct {
	DisplayName, Description string
	SortOrder                int32
	Enabled                  bool
}

// Service reads and changes the channels of an account.
type Service struct{ pool *pgxpool.Pool }

// New returns a service on the application pool.
func New(pool *pgxpool.Pool) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool}, nil
}

// Option sets how a change is guarded.
type Option func(*core.VersionCheck)

// ExpectVersion makes a change fail with a conflict unless the channel is at version v.
func ExpectVersion(v int32) Option {
	return func(c *core.VersionCheck) { n := int64(v); c.Expected = &n }
}

// Force makes a change skip the version check.
func Force() Option { return func(c *core.VersionCheck) { c.Force = true } }

func versionCheck(opts []Option) core.VersionCheck {
	var c core.VersionCheck
	for _, o := range opts {
		o(&c)
	}
	return c
}

// PageSpec orders and pages the list.
var PageSpec = page.Spec[Channel]{
	Fields: []page.Field[Channel]{
		{Name: "sort_order", Column: "c.sort_order", Kind: page.Int, Value: func(c Channel) string { return page.Int64Value(int64(c.SortOrder)) }},
		{Name: "channel_key", Column: "c.channel_key", Kind: page.Text, Value: func(c Channel) string { return c.ChannelKey }},
		{Name: "display_name", Column: "c.display_name", Kind: page.Text, Value: func(c Channel) string { return c.DisplayName }},
		{Name: "updated_at", Column: "c.updated_at", Kind: page.Time, Value: func(c Channel) string { return page.TimeValue(c.UpdatedAt) }},
		{Name: "created_at", Column: "c.created_at", Kind: page.Time, Value: func(c Channel) string { return page.TimeValue(c.CreatedAt) }},
	},
	Default: "sort_order",
	ID:      page.Field[Channel]{Name: "id", Column: "c.id::text", Kind: page.Text, Value: func(c Channel) string { return c.ID }},
}

// ListParams filter and page the list.
type ListParams struct {
	Query   string
	Enabled *bool
	Page    page.Query[Channel]
}

// ListResult is one page of channels.
type ListResult struct {
	Channels      []Channel
	NextPageToken string
	Total         int
}

const columns = `c.id::text,c.channel_key,c.display_name,COALESCE(c.description,''),c.sort_order,c.enabled,c.version,c.created_at,c.updated_at`

func scan(row pgx.Row) (Channel, error) {
	var c Channel
	err := row.Scan(&c.ID, &c.ChannelKey, &c.DisplayName, &c.Description, &c.SortOrder, &c.Enabled, &c.Version, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

// List returns a page of the channels of the account.
func (s *Service) List(ctx context.Context, actor core.Actor, q ListParams) (out ListResult, err error) {
	if q.Page.IsZero() {
		q.Page = page.First(PageSpec, page.DefaultSize)
	}
	enabled := ""
	if q.Enabled != nil {
		enabled = strconv.FormatBool(*q.Enabled)
	}
	err = core.InTx(ctx, s.pool, actor, core.PermChannelsRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(q.Query)
		where := ` WHERE ($1='%%' OR c.channel_key ILIKE $1 OR c.display_name ILIKE $1 OR COALESCE(c.description,'') ILIKE $1) AND ($2='' OR c.enabled::text=$2)`
		if e := tx.QueryRow(ctx, `SELECT count(*) FROM workspace_channels c`+where, like, enabled).Scan(&out.Total); e != nil {
			return fmt.Errorf("count channels: %w", e)
		}
		after, args := q.Page.After(3)
		rows, e := tx.Query(ctx, `SELECT `+columns+` FROM workspace_channels c`+where+` AND `+after+` ORDER BY `+q.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, q.Page.Fetch()), append([]any{like, enabled}, args...)...)
		if e != nil {
			return fmt.Errorf("list channels: %w", e)
		}
		defer rows.Close()
		var all []Channel
		for rows.Next() {
			c, e := scan(rows)
			if e != nil {
				return fmt.Errorf("read channel: %w", e)
			}
			all = append(all, c)
		}
		if e := rows.Err(); e != nil {
			return fmt.Errorf("list channels: %w", e)
		}
		out.Channels, out.NextPageToken = q.Page.Next(all)
		if out.Channels == nil {
			out.Channels = []Channel{}
		}
		return nil
	})
	return out, err
}

// Get returns one channel.
func (s *Service) Get(ctx context.Context, actor core.Actor, id string) (c Channel, err error) {
	err = core.InTx(ctx, s.pool, actor, core.PermChannelsRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		c, e = load(ctx, tx, actor.AccountID, id)
		return e
	})
	return c, err
}

func load(ctx context.Context, tx pgx.Tx, account, id string) (Channel, error) {
	if !core.IsUUID(id) {
		return Channel{}, core.Errorf(core.ErrNotFound, "channel not found")
	}
	c, e := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM workspace_channels c WHERE c.account_id=$1 AND c.id=$2`, account, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return Channel{}, core.Errorf(core.ErrNotFound, "channel not found")
	}
	if e != nil {
		return Channel{}, fmt.Errorf("load channel: %w", e)
	}
	return c, nil
}

// Create adds a channel to the account.
func (s *Service) Create(ctx context.Context, actor core.Actor, spec Spec) (c Channel, err error) {
	spec.ChannelKey = strings.TrimSpace(spec.ChannelKey)
	spec.DisplayName, spec.Description = strings.TrimSpace(spec.DisplayName), strings.TrimSpace(spec.Description)
	if err := validate(spec.ChannelKey, spec.DisplayName, spec.Description, spec.SortOrder, true); err != nil {
		return Channel{}, err
	}
	err = core.InTx(ctx, s.pool, actor, core.PermChannelsManage, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		c, e = scan(tx.QueryRow(ctx, `INSERT INTO workspace_channels AS c(account_id,channel_key,display_name,description,sort_order,enabled,created_by,updated_by) VALUES($1,$2,$3,NULLIF($4,''),$5,$6,$7,$7) RETURNING `+columns, actor.AccountID, spec.ChannelKey, spec.DisplayName, spec.Description, spec.SortOrder, spec.Enabled, actor.UserID))
		if e != nil {
			return writeError(e)
		}
		return record(ctx, tx, actor, "workspace_channel.create", c.ID, map[string]any{"channelKey": c.ChannelKey, "enabled": c.Enabled})
	})
	return c, err
}

// Update changes the display fields of a channel; its key stays.
func (s *Service) Update(ctx context.Context, actor core.Actor, id string, u Update, opts ...Option) (c Channel, err error) {
	check := versionCheck(opts)
	u.DisplayName, u.Description = strings.TrimSpace(u.DisplayName), strings.TrimSpace(u.Description)
	if err := validate("", u.DisplayName, u.Description, u.SortOrder, false); err != nil {
		return Channel{}, err
	}
	err = core.InTx(ctx, s.pool, actor, core.PermChannelsManage, func(ctx context.Context, tx pgx.Tx) error {
		current, e := lockVersion(ctx, tx, actor.AccountID, id)
		if e != nil {
			return e
		}
		if e := check.Check("channel", int64(current)); e != nil {
			return e
		}
		c, e = scan(tx.QueryRow(ctx, `UPDATE workspace_channels AS c SET display_name=$3,description=NULLIF($4,''),sort_order=$5,enabled=$6,version=version+1,updated_at=now(),updated_by=$7 WHERE c.account_id=$1 AND c.id=$2 RETURNING `+columns, actor.AccountID, id, u.DisplayName, u.Description, u.SortOrder, u.Enabled, actor.UserID))
		if e != nil {
			return writeError(e)
		}
		return record(ctx, tx, actor, "workspace_channel.update", c.ID, map[string]any{"channelKey": c.ChannelKey, "enabled": c.Enabled, "version": c.Version})
	})
	return c, err
}

// Delete removes a channel.
func (s *Service) Delete(ctx context.Context, actor core.Actor, id string, opts ...Option) error {
	check := versionCheck(opts)
	return core.InTx(ctx, s.pool, actor, core.PermChannelsManage, func(ctx context.Context, tx pgx.Tx) error {
		current, e := lockVersion(ctx, tx, actor.AccountID, id)
		if e != nil {
			return e
		}
		if e := check.Check("channel", int64(current)); e != nil {
			return e
		}
		stored, e := load(ctx, tx, actor.AccountID, id)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `DELETE FROM workspace_channels WHERE account_id=$1 AND id=$2`, actor.AccountID, id); e != nil {
			return fmt.Errorf("delete channel: %w", e)
		}
		if e := core.Audit(ctx, tx, actor, "workspace_channel.delete", "workspace_channel", id, map[string]any{"channelKey": stored.ChannelKey, "version": current}); e != nil {
			return e
		}
		return core.AppendOutbox(ctx, tx, actor.AccountID, "workspace_channel.deleted", map[string]any{"id": id})
	})
}

func lockVersion(ctx context.Context, tx pgx.Tx, account, id string) (int32, error) {
	if !core.IsUUID(id) {
		return 0, core.Errorf(core.ErrNotFound, "channel not found")
	}
	var v int32
	e := tx.QueryRow(ctx, `SELECT version FROM workspace_channels WHERE account_id=$1 AND id=$2 FOR UPDATE`, account, id).Scan(&v)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, core.Errorf(core.ErrNotFound, "channel not found")
	}
	if e != nil {
		return 0, fmt.Errorf("lock channel: %w", e)
	}
	return v, nil
}

func record(ctx context.Context, tx pgx.Tx, actor core.Actor, action, id string, detail map[string]any) error {
	if e := core.Audit(ctx, tx, actor, action, "workspace_channel", id, detail); e != nil {
		return e
	}
	return core.AppendOutbox(ctx, tx, actor.AccountID, action+"d", map[string]any{"id": id, "detail": detail})
}

func writeError(err error) error {
	switch core.PgCode(err) {
	case "23505":
		return core.Errorf(core.ErrConflict, "a channel with that key already exists")
	case "23514", "22P02":
		return core.Errorf(core.ErrInvalid, "the channel does not satisfy the resource rules")
	}
	return fmt.Errorf("save channel: %w", err)
}

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

func validate(key, name, description string, sortOrder int32, withKey bool) error {
	if withKey && !keyPattern.MatchString(key) {
		return core.Errorf(core.ErrInvalid, "the channel key uses lowercase letters, digits and underscores, starts with a letter and has at most 63 characters")
	}
	if name == "" || utf8.RuneCountInString(name) > 128 {
		return core.Errorf(core.ErrInvalid, "the display name is required and has at most 128 characters")
	}
	if utf8.RuneCountInString(description) > 2000 {
		return core.Errorf(core.ErrInvalid, "the description has at most 2000 characters")
	}
	if sortOrder < 0 || sortOrder > 999999 {
		return core.Errorf(core.ErrInvalid, "the sort order is between 0 and 999999")
	}
	return nil
}
