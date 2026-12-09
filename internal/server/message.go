package server

import (
	"fmt"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/commands"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/format"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/status"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/vt"
)

// message is a client's status line message (tmux's message_string and its flags).
type message struct {
	text         string
	ignoreStyles bool
	ignoreKeys   bool
	noFreeze     bool
}

// ShowMessage implements commands.Host: tmux's status_message_set. The message replaces the
// one shown, for Delay ms (display-time for -1; until a key for 0).
func (s *Server) ShowMessage(client, msg string, o commands.MessageOptions) {
	var c *attachedClient
	for _, a := range s.attached {
		if a.name == client && !a.gone {
			c = a
		}
	}
	if c == nil {
		return
	}
	s.clearMessage(c)
	m := &message{text: msg, ignoreStyles: o.IgnoreStyles, noFreeze: o.NoFreeze}
	c.message = m
	delay := o.Delay
	if delay == -1 {
		delay = int(c.session.Options.GetNumber("display-time"))
	}
	if delay > 0 {
		c.messageTimer = time.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
			s.post(func() {
				if c.message == m {
					s.clearMessage(c)
				}
			})
		})
	}
	if delay != 0 {
		m.ignoreKeys = o.IgnoreKeys
	}
	s.markDirty(c)
}

// clearMessage is status_message_clear: the message goes and the client is drawn again.
func (s *Server) clearMessage(c *attachedClient) {
	if c.message == nil {
		return
	}
	c.message = nil
	if c.messageTimer != nil {
		c.messageTimer.Stop()
		c.messageTimer = nil
	}
	s.markDirty(c)
}

// messageKey is the start of server_client_handle_key0 for a client showing a message: a key
// clears it, unless the message ignores keys, when the key is dropped. It reports whether the
// key goes on.
func (s *Server) messageKey(c *attachedClient) bool {
	if c.message == nil {
		return true
	}
	if c.message.ignoreKeys {
		return false
	}
	s.clearMessage(c)
	return true
}

// messageLines are the lines a client shows while it shows a message.
func (s *Server) messageLines(c *attachedClient) [][]vt.Cell {
	ctx := &format.Context{
		Tree:       s.tree,
		Server:     s.ServerInfo(),
		Clients:    s.clientFormats(),
		Now:        s.opts.Now,
		ItemClient: c.format,
	}
	ctx.Defaults(c.format, c.session, c.session.Current, nil)
	ctx.Buffer = s.buffers.Top() // format_defaults' top paste buffer
	var lines []status.Line
	if s.statusLineSize(c) > 0 {
		lines = s.statusLines(c)
	}
	return status.MessageLines(ctx, c.session.Options, c.tty.Sx, lines, c.message.text, c.message.ignoreStyles)
}

// inputDroppedMessage is the message for input dropped past pty.InputLimit (C12.15); tmux has
// none, as it keeps all of it.
const inputDroppedMessage = "Input to %s dropped: its program is not reading"

// inputDropped tells the clients attached to a pane's session that input to the pane was
// dropped: its program has not read pty.InputLimit of it. The PTY calls for it once for each
// overflow, at the first write it drops after one it kept.
func (s *Server) inputDropped(p *model.Pane) {
	if _, ok := s.panes[p]; !ok || p.Window == nil {
		return
	}
	msg := fmt.Sprintf(inputDroppedMessage, fmt.Sprintf("pane %%%d", p.ID))
	for _, c := range s.attached {
		if !c.gone && c.session == p.Window.Session() {
			s.ShowMessage(c.name, msg, commands.MessageOptions{Delay: -1, IgnoreStyles: true})
		}
	}
}

// popupInputDropped is inputDropped for a popup's program: its client is told.
func (s *Server) popupInputDropped(pd *popup) {
	if pd == nil || pd.gone {
		return
	}
	msg := fmt.Sprintf(inputDroppedMessage, "the popup")
	s.ShowMessage(pd.c.name, msg, commands.MessageOptions{Delay: -1, IgnoreStyles: true})
}
