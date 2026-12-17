package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/gorilla/websocket"
	"github.com/rivo/tview"
	"mangahub/pb"
	"mangahub/shared"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type event = shared.Event

var app = tview.NewApplication()
var pages = tview.NewPages()
var footer = tview.NewTextView().SetTextColor(tcell.ColorLightGreen)
var menu = tview.NewTextView().SetTextColor(tcell.ColorBlack)
var browser = tview.NewList().ShowSecondaryText(false)
var details = tview.NewTextView().SetWordWrap(true)
var library = tview.NewList().ShowSecondaryText(false)
var editor = tview.NewForm()
var notices = tview.NewTextView()
var history = tview.NewTextView()
var help = tview.NewTextView()
var token, tcpState, udpState, room, selected string
var editing string
var records = []event{}
var udp net.Conn
var ws *websocket.Conn
var generation, queryID int
var client = http.Client{Timeout: 4 * time.Second}

func show(msg string) { footer.SetText(msg) }
func status() {
	help.SetText(fmt.Sprintf("HTTP   %s   (catalog via Gin → gRPC)\nTCP    %s   %s\nUDP    %s   %s\nChat   %s\n\nTab / Shift+Tab   Move between controls\n↑ ↓ then Enter    Select a title or edit a library entry\nF1–F5             Switch sections\nCtrl+C            Exit\n\nAfter a server restart, restart this client and sign in again.\nAlerts are best effort. Reopen Library to reconcile missed updates.", shared.HTTP, shared.TCP, tcpState, shared.UDP, udpState, room))
}
func request(method, path string, in, out any, ok func()) {
	key := token
	go func() {
		data, _ := json.Marshal(in)
		req, e := http.NewRequest(method, "http://"+shared.HTTP+"/api/"+path, bytes.NewReader(data))
		if e == nil {
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("Content-Type", "application/json")
			var r *http.Response
			r, e = client.Do(req)
			if e == nil {
				defer r.Body.Close()
				if r.StatusCode >= 400 {
					var x struct{ Error string }
					json.NewDecoder(r.Body).Decode(&x)
					e = fmt.Errorf("%d  %s", r.StatusCode, x.Error)
				} else if out != nil {
					e = json.NewDecoder(r.Body).Decode(out)
				}
			}
		}
		app.QueueUpdateDraw(func() {
			if e != nil {
				show(e.Error())
			} else {
				ok()
			}
		})
	}()
}
func merge(v event) {
	for i, x := range records {
		if x.ID == v.ID {
			if x.Version >= v.Version {
				return
			}
			// Invalidate a stale draft before it can overwrite the new version.
			if editing == v.ID {
				if editor.HasFocus() {
					app.SetFocus(library)
				}
				editor.Clear(true).SetTitle(" Updated · Enter to edit again ")
				editing = ""
			}
			records[i] = v
			drawLibrary()
			return
		}
	}
	records = append(records, v)
	drawLibrary()
}
func drawLibrary() {
	pos := library.GetCurrentItem()
	library.Clear()
	for _, v := range records {
		library.AddItem(fmt.Sprintf("%s   ·   %d   %s", v.ID, v.Chapter, v.Status), "", 0, func() {
			editing = v.ID
			states := []string{"plan-to-read", "reading", "completed"}
			index := 0
			for i, x := range states {
				if x == v.Status {
					index = i
				}
			}
			editor.Clear(true).AddInputField("Chapter", strconv.Itoa(v.Chapter), 8, tview.InputFieldInteger, nil).AddDropDown("Status", states, index, nil).AddButton("Save", func() {
				n, e := strconv.Atoi(editor.GetFormItem(0).(*tview.InputField).GetText())
				if e != nil {
					show("Enter a chapter number")
					return
				}
				_, state := editor.GetFormItem(1).(*tview.DropDown).GetCurrentOption()
				var saved event
				request("PUT", "library/"+v.ID+"/progress", event{Chapter: n, Status: state}, &saved, func() {
					merge(saved)
					show("Saved " + v.ID)
					if front, _ := pages.GetFrontPage(); front == "Library" {
						app.SetFocus(library)
					}
				})
			}).AddButton("Back", func() { app.SetFocus(library) })
			editor.SetTitle(" " + v.ID + " ")
			editor.SetFocus(0)
			app.SetFocus(editor)
		})
	}
	if pos >= 0 && pos < len(records) {
		library.SetCurrentItem(pos)
	}
}
func search(q string) {
	queryID++
	id := queryID
	selected = ""
	details.Clear()
	browser.Clear()
	var list []*pb.Manga
	request("GET", "manga?q="+url.QueryEscape(q), nil, &list, func() {
		if id != queryID {
			return
		}
		show(fmt.Sprintf("%d results  ·  Enter for details", len(list)))
		for _, m := range list {
			browser.AddItem(m.Title, "", 0, func() {
				selected = m.Id
				details.SetText("Loading…")
				var d pb.Manga
				request("GET", "manga/"+m.Id, nil, &d, func() {
					if selected != m.Id || id != queryID {
						return
					}
					details.SetText(fmt.Sprintf("%s\nby %s\n\n%s  ·  %s\n%d chapters\n\n%s\n\nPress Ctrl+A to add.", d.Title, d.Author, d.Genres, d.Status, d.TotalChapters, d.Description))
				})
			})
		}
		if front, _ := pages.GetFrontPage(); front == "Browse" && len(list) > 0 {
			app.SetFocus(browser)
		}
	})
}
func switchPage(name string) {
	pages.SwitchToPage(name)
	show(name)
	switch name {
	case "Browse":
		app.SetFocus(browser)
	case "Library":
		app.SetFocus(library)
		var list []event
		request("GET", "library", nil, &list, func() {
			for _, x := range list {
				merge(x)
			}
			if len(records) == 0 {
				show("Empty library  ·  Add a title from F1")
			}
		})
	case "Help":
		status()
	}
}
func progress(key string) {
	c, e := net.DialTimeout("tcp", shared.TCP, 3*time.Second)
	if e == nil {
		defer c.Close()
		json.NewEncoder(c).Encode(event{Type: "auth", Token: key})
		dec := json.NewDecoder(c)
		for {
			var v event
			if dec.Decode(&v) != nil {
				break
			}
			app.QueueUpdateDraw(func() {
				if v.Type == "ready" {
					tcpState = "Connected"
					status()
				} else {
					merge(v)
					show(fmt.Sprintf("TCP  ·  %s updated to chapter %d", v.ID, v.Chapter))
				}
			})
		}
	}
	app.QueueUpdateDraw(func() { tcpState = "Offline"; status(); show("Progress sync offline  ·  F5 for help") })
}
func alerts() {
	c, e := net.Dial("udp", shared.UDP)
	if e != nil {
		app.QueueUpdateDraw(func() { show(e.Error()) })
		return
	}
	app.QueueUpdateDraw(func() { udp = c; udpState = "Unsubscribed"; status() })
	buf := make([]byte, 4096)
	for {
		n, e := c.Read(buf)
		if e != nil {
			app.QueueUpdateDraw(func() { udpState = "No response"; status() })
			time.Sleep(time.Second)
			continue
		}
		var v event
		if json.Unmarshal(buf[:n], &v) != nil {
			continue
		}
		app.QueueUpdateDraw(func() {
			if v.Type == "new_chapter" {
				line := fmt.Sprintf("New chapter   %s   #%d", v.ID, v.Chapter)
				fmt.Fprintln(notices, line)
				notices.ScrollToEnd()
				show(line)
			} else {
				udpState = v.Type + " acknowledged"
				show(udpState)
				status()
			}
		})
	}
}
func subscribe(action string) {
	if udp == nil {
		show("UDP unavailable")
		return
	}
	data, _ := json.Marshal(event{Type: action, Token: token})
	_, e := udp.Write(data)
	if e != nil {
		show(e.Error())
		return
	}
	udpState = action + " pending  ·  retry if no reply"
	show(udpState)
	status()
}
func join(name string) {
	generation++
	id := generation
	if ws != nil {
		ws.Close()
		ws = nil
	}
	room = "Connecting"
	status()
	history.Clear()
	key := token
	go func() {
		dial := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
		w, _, e := dial.Dial("ws://"+shared.HTTP+"/ws?room="+url.QueryEscape(name), http.Header{"Authorization": {"Bearer " + key}})
		if e == nil {
			defer w.Close()
			for {
				var v event
				if w.ReadJSON(&v) != nil {
					break
				}
				app.QueueUpdateDraw(func() {
					if generation != id {
						return
					}
					if v.Type == "ready" {
						ws = w
						room = name
						status()
						show("Joined " + room)
					} else {
						fmt.Fprintf(history, "%s  ›  %s\n", v.User, v.Text)
						history.ScrollToEnd()
					}
				})
			}
		}
		app.QueueUpdateDraw(func() {
			if generation == id {
				ws = nil
				room = "Offline"
				status()
				show("Chat offline  ·  check room name and rejoin")
			}
		})
	}()
}
func main() {
	menu.SetBackgroundColor(tcell.ColorLightSkyBlue)
	menu.SetText("  MANGA HUB    /    Sign in or create a local account")
	login := tview.NewForm()
	login.SetBorder(true).SetTitle(" Welcome ")
	login.AddInputField("Username", "", 26, nil, nil).AddPasswordField("Password", "", 26, '•', nil)
	busy := false
	for _, action := range []string{"Login", "Register"} {
		login.AddButton(action, func() {
			if busy {
				return
			}
			user := login.GetFormItem(0).(*tview.InputField).GetText()
			pass := login.GetFormItem(1).(*tview.InputField).GetText()
			var res event
			request("POST", "auth/"+strings.ToLower(action), map[string]string{"username": user, "password": pass}, &res, func() {
				if busy {
					return
				}
				if action == "Register" {
					show("Registered  ·  choose Login")
					return
				}
				busy = true
				token = res.Token
				login.Clear(true)
				menu.SetText("  MH   F1 Browse   F2 Library   F3 Chat   F4 Alerts   F5 Help    " + user)
				switchPage("Browse")
				search("")
				go progress(token)
				go alerts()
			})
		})
	}
	input := tview.NewInputField().SetLabel(" Search title  ").SetPlaceholder("Enter to search all")
	input.SetDoneFunc(func(k tcell.Key) {
		if k == tcell.KeyEnter {
			search(input.GetText())
		} else {
			app.SetFocus(browser)
		}
	})
	browser.SetBorder(true).SetTitle(" Titles · Tab to search ")
	details.SetBorder(true).SetTitle(" Details ")
	browser.SetInputCapture(func(k *tcell.EventKey) *tcell.EventKey {
		if k.Key() == tcell.KeyTab {
			app.SetFocus(input)
			return nil
		}
		return k
	})
	library.SetBorder(true).SetTitle(" My library · Enter to edit ")
	editor.SetBorder(true)
	chat := tview.NewForm()
	chat.AddInputField("Room", "general", 20, nil, nil).AddButton("Join", nil)
	msg := tview.NewInputField().SetLabel(" Message  ").SetPlaceholder("Enter to send · Tab to change room")
	msg.SetDoneFunc(func(k tcell.Key) {
		if k != tcell.KeyEnter {
			app.SetFocus(chat)
			return
		}
		if ws == nil {
			show("Join a room first")
			return
		}
		line := strings.TrimSpace(msg.GetText())
		if len(line) == 0 || len(line) > 512 {
			show("Use 1–512 bytes")
			return
		}
		ws.SetWriteDeadline(time.Now().Add(time.Second))
		if ws.WriteJSON(event{Type: "chat", Room: room, Text: line}) != nil {
			show("Send failed")
			return
		}
		msg.SetText("")
	})
	chat.GetButton(0).SetSelectedFunc(func() { join(chat.GetFormItem(0).(*tview.InputField).GetText()); app.SetFocus(msg) })
	buttons := tview.NewForm().AddButton("Subscribe", func() { subscribe("subscribe") }).AddButton("Unsubscribe", func() { subscribe("unsubscribe") })
	row := func() *tview.Flex { return tview.NewFlex().SetDirection(tview.FlexRow) }
	pages.AddPage("Login", login, true, true)
	pages.AddPage("Browse", row().AddItem(input, 2, 0, false).AddItem(tview.NewFlex().AddItem(browser, 0, 2, true).AddItem(details, 0, 3, false), 0, 1, true), true, false)
	pages.AddPage("Library", tview.NewFlex().AddItem(library, 0, 1, true).AddItem(editor, 0, 1, false), true, false)
	pages.AddPage("Chat", row().AddItem(chat, 6, 0, true).AddItem(history, 0, 1, false).AddItem(msg, 2, 0, false), true, false)
	pages.AddPage("Alerts", row().AddItem(buttons, 4, 0, true).AddItem(notices, 0, 1, false), true, false)
	pages.AddPage("Help", help, true, false)
	app.SetInputCapture(func(k *tcell.EventKey) *tcell.EventKey {
		if token != "" {
			if k.Key() >= tcell.KeyF1 && k.Key() <= tcell.KeyF5 {
				switchPage([]string{"Browse", "Library", "Chat", "Alerts", "Help"}[k.Key()-tcell.KeyF1])
				return nil
			}
			if front, _ := pages.GetFrontPage(); front == "Browse" && k.Key() == tcell.KeyCtrlA && selected != "" {
				var v event
				request("POST", "library", event{ID: selected}, &v, func() { merge(v); show("Added " + v.ID + "  ·  F2 to edit") })
				return nil
			}
		}
		return k
	})
	show("Tab to move  ·  Enter to select  ·  Ctrl+C to quit")
	shared.Must(app.SetRoot(row().AddItem(menu, 2, 0, false).AddItem(pages, 0, 1, true).AddItem(footer, 2, 0, false), true).Run())
}
