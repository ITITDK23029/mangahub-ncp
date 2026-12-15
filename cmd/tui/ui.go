package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Rule for this file: widgets are only touched on the tview event loop.
// Network calls run in goroutines and hand their result back with
// app.QueueUpdateDraw, so the UI stays responsive and widgets are safe.

type tui struct {
	app      *tview.Application
	pages    *tview.Pages
	status   *tview.TextView
	api      *apiClient
	username string

	modal     string         // name of the open modal page, "" if none
	prevFocus tview.Primitive // focus to restore when the modal closes

	loginForm   *tview.Form
	searchInput *tview.InputField
	resultList  *tview.List
	details     *tview.TextView
	results     []manga
	searchSeq   int
	selectedID  string

	libTable   *tview.Table
	libEntries []libEntry
	libSeq     int
}

func newTUI(api *apiClient) *tui {
	t := &tui{app: tview.NewApplication(), pages: tview.NewPages(), api: api}
	t.status = tview.NewTextView().SetDynamicColors(true)

	t.buildLogin()
	t.buildBrowser()
	t.buildLibrary()

	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(t.pages, 0, 1, true).
		AddItem(t.status, 1, 0, false)
	t.app.SetRoot(root, true)
	t.app.SetInputCapture(t.globalKeys)
	t.setStatus("Log in or register to start.", false)
	t.app.SetFocus(t.loginForm)
	return t
}

// ---------- helpers ----------

const keyHint = " [gray]| F1 Help  F2 Browse  F3 Library  F8 Logout  F10 Quit"

func (t *tui) setStatus(msg string, isErr bool) {
	color := "green"
	if isErr {
		color = "red"
	}
	t.status.SetText(fmt.Sprintf("[%s]%s%s", color, tview.Escape(msg), keyHint))
}

func center(p tview.Primitive, w, h int) tview.Primitive {
	return tview.NewFlex().
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(nil, 0, 1, false).
			AddItem(p, h, 0, true).
			AddItem(nil, 0, 1, false), w, 0, true).
		AddItem(nil, 0, 1, false)
}

func (t *tui) openModal(name string, p tview.Primitive) {
	if t.modal != "" {
		t.closeModal()
	}
	t.prevFocus = t.app.GetFocus()
	t.pages.AddPage(name, p, true, true)
	t.modal = name
	t.app.SetFocus(p)
}

func (t *tui) closeModal() {
	if t.modal == "" {
		return
	}
	t.pages.RemovePage(t.modal)
	t.modal = ""
	if t.prevFocus != nil {
		t.app.SetFocus(t.prevFocus)
	}
}

func (t *tui) showMessage(text string) {
	m := tview.NewModal().SetText(text).AddButtons([]string{"OK"}).
		SetDoneFunc(func(int, string) { t.closeModal() })
	t.openModal("message", m)
}

func (t *tui) switchTo(page string, focus tview.Primitive) {
	if t.modal != "" {
		t.closeModal()
	}
	t.pages.SwitchToPage(page)
	t.app.SetFocus(focus)
}

func (t *tui) globalKeys(ev *tcell.EventKey) *tcell.EventKey {
	if ev.Key() == tcell.KeyF10 {
		t.app.Stop()
		return nil
	}
	if t.api.Token() == "" || t.modal != "" {
		return ev // not logged in, or a dialog is open: only F10 is global
	}
	switch ev.Key() {
	case tcell.KeyF1:
		t.showHelp()
		return nil
	case tcell.KeyF2:
		t.showBrowser()
		return nil
	case tcell.KeyF3:
		t.showLibrary()
		return nil
	case tcell.KeyF8:
		t.logout()
		return nil
	}
	return ev
}

func (t *tui) logout() {
	t.api.SetToken("")
	t.username = ""
	t.results, t.libEntries, t.selectedID = nil, nil, ""
	t.resultList.Clear()
	t.details.SetText("")
	t.renderLibrary()
	t.switchTo("login", t.loginForm)
	t.setStatus("Logged out.", false)
}

// ---------- login / register ----------

func (t *tui) buildLogin() {
	form := tview.NewForm()
	form.AddInputField("Username", "", 30, nil, nil)
	form.AddPasswordField("Password", "", 30, '*', nil)
	form.AddButton("Login", func() { t.doAuth(form, false) })
	form.AddButton("Register", func() { t.doAuth(form, true) })
	form.AddButton("Quit", func() { t.app.Stop() })
	form.SetBorder(true)
	form.SetTitle(" MangaHub - Login / Register ")
	t.loginForm = form
	t.pages.AddPage("login", center(form, 60, 13), true, true)
}

func (t *tui) doAuth(form *tview.Form, register bool) {
	user := strings.TrimSpace(form.GetFormItemByLabel("Username").(*tview.InputField).GetText())
	pass := form.GetFormItemByLabel("Password").(*tview.InputField).GetText()
	if user == "" || pass == "" {
		t.setStatus("Enter a username and a password.", true)
		return
	}
	t.setStatus("Contacting the backend...", false)
	go func() {
		var err error
		if register {
			err = t.api.Register(user, pass)
		}
		if err == nil {
			err = t.api.Login(user, pass)
		}
		t.app.QueueUpdateDraw(func() {
			if err != nil {
				t.setStatus(err.Error(), true)
				return
			}
			form.GetFormItemByLabel("Password").(*tview.InputField).SetText("")
			t.username = user
			t.setStatus("Logged in as "+user, false)
			t.showBrowser()
		})
	}()
}

// ---------- manga browser + details ----------

func (t *tui) buildBrowser() {
	t.searchInput = tview.NewInputField().SetLabel("Search: ").SetFieldWidth(0)
	t.searchInput.SetBorder(true)
	t.searchInput.SetTitle(" Title or author (Enter = search, empty = list all) ")
	t.searchInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			t.search(t.searchInput.GetText())
		case tcell.KeyTab, tcell.KeyDown:
			t.app.SetFocus(t.resultList)
		}
	})

	t.resultList = tview.NewList().ShowSecondaryText(true)
	t.resultList.SetBorder(true)
	t.resultList.SetTitle(" Results (a = add to library, / = search) ")
	t.resultList.SetChangedFunc(func(i int, _ string, _ string, _ rune) { t.onSelect(i) })
	t.resultList.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		switch {
		case ev.Key() == tcell.KeyRune && ev.Rune() == 'a':
			t.addSelected()
			return nil
		case ev.Key() == tcell.KeyRune && ev.Rune() == '/', ev.Key() == tcell.KeyTab, ev.Key() == tcell.KeyBacktab:
			t.app.SetFocus(t.searchInput)
			return nil
		}
		return ev
	})

	t.details = tview.NewTextView().SetDynamicColors(true).SetWordWrap(true)
	t.details.SetBorder(true)
	t.details.SetTitle(" Details ")

	body := tview.NewFlex().
		AddItem(t.resultList, 0, 2, true).
		AddItem(t.details, 0, 3, false)
	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(t.searchInput, 3, 0, true).
		AddItem(body, 0, 1, false)
	t.pages.AddPage("browser", page, true, false)
}

func (t *tui) showBrowser() {
	t.switchTo("browser", t.searchInput)
	if len(t.results) == 0 {
		t.search("")
	}
}

func (t *tui) search(q string) {
	t.searchSeq++
	seq := t.searchSeq
	t.setStatus("Searching...", false)
	go func() {
		res, err := t.api.Search(q)
		t.app.QueueUpdateDraw(func() {
			if seq != t.searchSeq {
				return // a newer search replaced this one
			}
			if err != nil {
				t.setStatus(err.Error(), true)
				return
			}
			t.results = res
			t.resultList.Clear()
			for _, m := range res {
				t.resultList.AddItem(m.Title, m.Author, 0, nil)
			}
			if len(res) == 0 {
				t.selectedID = ""
				t.details.SetText("No manga found.")
				t.setStatus("0 results", false)
				return
			}
			t.setStatus(fmt.Sprintf("%d results", len(res)), false)
			t.resultList.SetCurrentItem(0)
			t.onSelect(0)
		})
	}()
}

func renderManga(m manga) string {
	return fmt.Sprintf("[yellow::b]%s[-:-:-]\n[gray]by[-] %s\n\n[gray]Genres:[-] %s\n[gray]Status:[-] %s\n[gray]Chapters:[-] %d\n\n%s",
		tview.Escape(m.Title), tview.Escape(m.Author), tview.Escape(strings.Join(m.Genres, ", ")),
		tview.Escape(m.Status), m.TotalChapters, tview.Escape(m.Description))
}

// onSelect shows the search result at once, then asks the backend for the
// details (GET /api/manga/:id, which reaches the catalog over gRPC).
func (t *tui) onSelect(i int) {
	if i < 0 || i >= len(t.results) {
		return
	}
	m := t.results[i]
	t.selectedID = m.ID
	t.details.SetText(renderManga(m))
	go func() {
		fresh, err := t.api.GetManga(m.ID)
		t.app.QueueUpdateDraw(func() {
			if t.selectedID != m.ID {
				return // the user moved to another manga meanwhile
			}
			if err != nil {
				t.setStatus("Details: "+err.Error(), true)
				return
			}
			t.details.SetText(renderManga(*fresh))
		})
	}()
}

func (t *tui) addSelected() {
	i := t.resultList.GetCurrentItem()
	if i < 0 || i >= len(t.results) {
		return
	}
	m := t.results[i]
	t.setStatus("Adding "+m.Title+"...", false)
	go func() {
		_, err := t.api.AddToLibrary(m.ID)
		t.app.QueueUpdateDraw(func() {
			if err != nil {
				t.setStatus(err.Error(), true)
				t.showMessage(err.Error())
				return
			}
			t.setStatus("Added "+m.Title+" to your library.", false)
		})
	}()
}

// ---------- library + update chapter ----------

func (t *tui) buildLibrary() {
	t.libTable = tview.NewTable().SetSelectable(true, false).SetFixed(1, 0)
	t.libTable.SetBorder(true)
	t.libTable.SetTitle(" My Library (Enter or u = update chapter, r = refresh) ")
	t.libTable.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if ev.Key() == tcell.KeyRune {
			switch ev.Rune() {
			case 'u':
				t.openUpdate()
				return nil
			case 'r':
				t.loadLibrary()
				return nil
			}
		}
		return ev
	})
	t.libTable.SetSelectedFunc(func(row, col int) { t.openUpdate() })
	t.pages.AddPage("library", t.libTable, true, false)
}

func (t *tui) showLibrary() {
	t.switchTo("library", t.libTable)
	t.loadLibrary()
}

func (t *tui) loadLibrary() {
	t.libSeq++
	seq := t.libSeq
	go func() {
		entries, err := t.api.Library()
		t.app.QueueUpdateDraw(func() {
			if seq != t.libSeq {
				return
			}
			if err != nil {
				t.setStatus(err.Error(), true)
				return
			}
			t.libEntries = entries
			t.renderLibrary()
			t.setStatus(fmt.Sprintf("%d manga in your library", len(entries)), false)
		})
	}()
}

func (t *tui) renderLibrary() {
	t.libTable.Clear()
	for c, h := range []string{"Title", "Status", "Chapter", "Total", "Version"} {
		t.libTable.SetCell(0, c, tview.NewTableCell(h).
			SetTextColor(tcell.ColorYellow).SetSelectable(false).SetExpansion(1))
	}
	for r, e := range t.libEntries {
		cells := []string{
			e.Title, e.Status,
			strconv.FormatInt(e.CurrentChapter, 10),
			strconv.Itoa(int(e.TotalChapters)),
			strconv.FormatInt(e.Version, 10),
		}
		for c, s := range cells {
			t.libTable.SetCell(r+1, c, tview.NewTableCell(tview.Escape(s)).SetExpansion(1))
		}
	}
	if len(t.libEntries) > 0 {
		t.libTable.Select(1, 0)
	}
}

// applyEntry replaces one library row with the backend's fresh copy.
func (t *tui) applyEntry(e libEntry) {
	row, _ := t.libTable.GetSelection()
	for i := range t.libEntries {
		if t.libEntries[i].MangaID == e.MangaID {
			t.libEntries[i] = e
		}
	}
	t.renderLibrary()
	if row >= 1 && row <= len(t.libEntries) {
		t.libTable.Select(row, 0)
	}
}

func (t *tui) openUpdate() {
	row, _ := t.libTable.GetSelection()
	idx := row - 1
	if idx < 0 || idx >= len(t.libEntries) {
		return
	}
	e := t.libEntries[idx]
	statuses := []string{"plan-to-read", "reading", "completed"}
	initial := 0
	for i, s := range statuses {
		if s == e.Status {
			initial = i
		}
	}

	form := tview.NewForm()
	form.AddInputField("Chapter", strconv.FormatInt(e.CurrentChapter, 10), 10, nil, nil)
	form.AddDropDown("Status", statuses, initial, nil)
	form.AddButton("Save", func() {
		chText := form.GetFormItemByLabel("Chapter").(*tview.InputField).GetText()
		_, status := form.GetFormItemByLabel("Status").(*tview.DropDown).GetCurrentOption()
		ch, err := strconv.ParseInt(strings.TrimSpace(chText), 10, 64)
		if err != nil {
			t.setStatus("Chapter must be a whole number.", true)
			return
		}
		t.closeModal()
		t.setStatus("Saving...", false)
		go func() {
			upd, err := t.api.UpdateProgress(e.MangaID, ch, status)
			t.app.QueueUpdateDraw(func() {
				if err != nil {
					t.setStatus(err.Error(), true)
					t.showMessage(err.Error()) // e.g. "current_chapter 701 is above total_chapters 700"
					return
				}
				t.applyEntry(*upd)
				t.setStatus(fmt.Sprintf("Saved: %s, chapter %d (version %d)", upd.Title, upd.CurrentChapter, upd.Version), false)
			})
		}()
	})
	form.AddButton("Cancel", func() { t.closeModal() })
	form.SetBorder(true)
	form.SetTitle(fmt.Sprintf(" %s (total %d chapters) ", tview.Escape(e.Title), e.TotalChapters))
	t.openModal("update", center(form, 56, 11))
}

// ---------- help / connection status ----------

func (t *tui) showHelp() {
	base := fmt.Sprintf("Backend: %s\nUser: %s\n\nKeys\n  F2 Browse   F3 Library   F8 Logout   F10 Quit\n  Browse: Enter = search, Tab/Down = list, a = add to library\n  Library: Enter or u = update chapter, r = refresh\n",
		t.api.base, t.username)
	m := tview.NewModal().SetText(base + "\nChecking the backend...").AddButtons([]string{"Close"}).
		SetDoneFunc(func(int, string) { t.closeModal() })
	t.openModal("help", m)
	go func() {
		err := t.api.Health()
		t.app.QueueUpdateDraw(func() {
			if t.modal != "help" {
				return
			}
			if err != nil {
				m.SetText(base + "\nConnection: " + err.Error())
			} else {
				m.SetText(base + "\nConnection: OK")
			}
		})
	}()
}
