package main

import (
	"bufio"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"mangahub/shared"
	"net"
	"strings"
	"sync"
	"time"
)

type peer struct {
	a     *jwt.RegisteredClaims
	room  string
	out   chan shared.Event
	close func() error
}
type hub struct {
	clients, subs sync.Map
	udp           net.PacketConn
}

func (s *server) start(t net.Listener, u net.PacketConn) {
	s.udp = u
	go s.subscriptions()
	go func() {
		for {
			c, e := t.Accept()
			if e != nil {
				return
			}
			go s.stream(c)
		}
	}()
}
func (h *hub) broadcast(v shared.Event, a *jwt.RegisteredClaims) {
	h.clients.Range(func(k, _ any) bool {
		p := k.(*peer)
		if v.Type == "chat" && p.room == v.Room || v.Type == "progress_updated" && p.room == "" && p.a.Subject == a.Subject && p.a.ID != a.ID {
			select {
			case p.out <- v:
			default:
				p.close()
			}
		}
		return true
	})
}

// One writer per connection. A slow reader cannot stall other clients.
func (h *hub) join(p *peer, send func(shared.Event) error) func() {
	done := make(chan struct{})
	p.out = make(chan shared.Event, 64)
	p.out <- shared.Event{Type: "ready", Room: p.room}
	h.clients.Store(p, true)
	go func() {
		defer p.close()
		timer := time.NewTimer(time.Until(p.a.ExpiresAt.Time))
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-timer.C:
				return
			case v := <-p.out:
				if send(v) != nil {
					return
				}
			}
		}
	}()
	return func() { h.clients.Delete(p); close(done) }
}
func (s *server) stream(c net.Conn) {
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b := bufio.NewScanner(c)
	var v shared.Event
	if !b.Scan() || json.Unmarshal(b.Bytes(), &v) != nil || v.Type != "auth" {
		return
	}
	a := s.verify(v.Token)
	if a == nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	enc := json.NewEncoder(c)
	leave := s.join(&peer{a: a, close: c.Close}, func(v shared.Event) error { c.SetWriteDeadline(time.Now().Add(3 * time.Second)); return enc.Encode(v) })
	defer leave()
	b.Scan()
}
func (s *server) chat(c *gin.Context) {
	room := c.Query("room")
	if !nameOK.MatchString(room) {
		fail(c, 400, "Invalid room")
		return
	}
	up := websocket.Upgrader{}
	w, e := up.Upgrade(c.Writer, c.Request, nil)
	if e != nil {
		return
	}
	defer w.Close()
	w.SetReadLimit(4096)
	a := claims(c)
	leave := s.join(&peer{a: a, room: room, close: w.Close}, func(v shared.Event) error { w.SetWriteDeadline(time.Now().Add(3 * time.Second)); return w.WriteJSON(v) })
	defer leave()
	for {
		var v shared.Event
		if w.ReadJSON(&v) != nil {
			return
		}
		if v.Type == "chat" && v.Room == room && strings.TrimSpace(v.Text) != "" && len(v.Text) <= 512 {
			s.broadcast(shared.Event{Type: "chat", Room: room, Text: v.Text, User: a.Subject}, a)
		}
	}
}

type subscription struct {
	addr    net.Addr
	expires time.Time
}

func (s *server) subscriptions() {
	buf := make([]byte, 4096)
	for {
		n, addr, e := s.udp.ReadFrom(buf)
		if e != nil {
			return
		}
		var v shared.Event
		if json.Unmarshal(buf[:n], &v) != nil {
			continue
		}
		a := s.verify(v.Token)
		if a == nil {
			continue
		}
		switch v.Type {
		case "subscribe":
			s.subs.Store(a.ID, subscription{addr, a.ExpiresAt.Time})
		case "unsubscribe":
			s.subs.Delete(a.ID)
		default:
			continue
		}
		data, _ := json.Marshal(shared.Event{Type: v.Type})
		s.udp.WriteTo(data, addr)
	}
}
func (s *server) announce(v shared.Event) {
	data, _ := json.Marshal(v)
	s.subs.Range(func(k, x any) bool {
		sub := x.(subscription)
		if time.Now().Before(sub.expires) {
			s.udp.WriteTo(data, sub.addr)
		} else {
			s.subs.CompareAndDelete(k, x)
		}
		return true
	})
}
