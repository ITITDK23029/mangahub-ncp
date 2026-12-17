package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"io"
	"mangahub/pb"
	"mangahub/shared"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type event = shared.Event

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func TestSystem(t *testing.T) {
	dir := t.TempDir()
	admin, password := rand.Text(), rand.Text()
	for _, name := range []string{"catalog", "backend"} {
		args := []string{"build", "-o", filepath.Join(dir, name), "../cmd/" + name}
		if os.Getenv("MH_RACE") == "1" {
			args = append([]string{"build", "-race"}, args[1:]...)
		}
		out, e := exec.Command("go", args...).CombinedOutput()
		if e != nil {
			t.Fatal(string(out))
		}
	}
	port := func() string {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		check(t, e)
		defer l.Close()
		return l.Addr().String()
	}
	api, tcp, rpc := port(), port(), port()
	sock, e := net.ListenPacket("udp", "127.0.0.1:0")
	check(t, e)
	udp := sock.LocalAddr().String()
	sock.Close()
	start := func(name, addr string) func() {
		cmd := exec.Command(filepath.Join(dir, name))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "USER_DB=users.db", "CATALOG_DB=catalog.db", "HTTP_ADDR="+api, "TCP_ADDR="+tcp, "RPC_ADDR="+rpc, "UDP_ADDR="+udp, "ADMIN_KEY="+admin, "JWT_SECRET=", "GIN_MODE=release", "GORACE=halt_on_error=1")
		cmd.Stderr = os.Stderr
		check(t, cmd.Start())
		stopped := false
		stop := func() {
			if !stopped {
				stopped = true
				cmd.Process.Kill()
				cmd.Wait()
				if cmd.ProcessState.ExitCode() == 66 {
					t.Error("race detected")
				}
			}
		}
		t.Cleanup(stop)
		for i := 0; i < 150; i++ {
			c, e := net.DialTimeout("tcp", addr, time.Second)
			if e == nil {
				c.Close()
				return stop
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("startup failed", name)
		return nil
	}
	stopCat := start("catalog", rpc)
	stopAPI := start("backend", api)
	client := http.Client{Timeout: 4 * time.Second}
	call := func(method, path, key string, body any, want int, out any) {
		t.Helper()
		b, _ := json.Marshal(body)
		r, e := http.NewRequest(method, "http://"+api+"/api/"+path, bytes.NewReader(b))
		check(t, e)
		r.Header.Set("Authorization", "Bearer "+key)
		if key == admin {
			r.Header.Set("X-Admin-Key", key)
		}
		res, e := client.Do(r)
		check(t, e)
		defer res.Body.Close()
		data, e := io.ReadAll(res.Body)
		check(t, e)
		if res.StatusCode != want {
			t.Fatalf("%s expected %d got %d %s", path, want, res.StatusCode, data)
		}
		if out != nil {
			check(t, json.Unmarshal(data, out))
		}
	}
	login := func(user string, register bool) string {
		cred := map[string]string{"username": user, "password": password}
		if register {
			call("POST", "auth/register", "", cred, 201, nil)
		}
		var v event
		call("POST", "auth/login", "", cred, 200, &v)
		return v.Token
	}
	a, b, c := login("alice", true), login("alice", false), login("chris", true)
	call("POST", "auth/login", "", map[string]string{"username": "alice", "password": rand.Text()}, 401, nil)
	call("GET", "library", "", nil, 401, nil)
	var results []pb.Manga
	call("GET", "manga?q=rain", a, nil, 200, &results)
	if len(results) != 1 {
		t.Fatal("search")
	}
	call("GET", "manga?q=nothing", a, nil, 200, &results)
	if len(results) != 0 {
		t.Fatal("empty search")
	}
	call("GET", "manga/unknown", a, nil, 404, nil)
	conn, e := grpc.NewClient(rpc, grpc.WithTransportCredentials(insecure.NewCredentials()))
	check(t, e)
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, e = pb.NewCatalogClient(conn).UpdateChapters(ctx, &pb.Query{Id: "after-rain", Increment: -1})
	if status.Code(e) != codes.InvalidArgument {
		t.Fatal(e)
	}
	item := event{ID: "after-rain", Status: "reading", Chapter: 12}
	call("POST", "library", a, item, 201, nil)
	call("POST", "library", a, item, 409, nil)
	path := "library/after-rain/progress"
	call("PUT", path, c, item, 404, nil)
	var other []event
	call("GET", "library", c, nil, 200, &other)
	if len(other) != 0 {
		t.Fatal("private library exposed")
	}
	call("PUT", path, a, event{Status: "reading", Chapter: 21}, 400, nil)
	t.Log("HTTP and gRPC validation passed")
	dial := func(network, addr string) net.Conn {
		p, e := net.DialTimeout(network, addr, time.Second)
		check(t, e)
		t.Cleanup(func() { p.Close() })
		return p
	}
	read := func(p net.Conn, want string) event {
		t.Helper()
		p.SetReadDeadline(time.Now().Add(time.Second))
		if want == "" {
			p.SetReadDeadline(time.Now().Add(180 * time.Millisecond))
		}
		var v event
		e := json.NewDecoder(p).Decode(&v)
		if want == "" {
			if err, ok := e.(net.Error); !ok || !err.Timeout() {
				t.Fatal("expected silence", v.Type, e)
			}
			return v
		}
		check(t, e)
		if v.Type != want {
			t.Fatal(v.Type)
		}
		return v
	}
	stream := func(key string) net.Conn {
		p := dial("tcp", tcp)
		check(t, json.NewEncoder(p).Encode(event{Type: "auth", Token: key}))
		read(p, "ready")
		return p
	}
	// TCP must wait for the delimiter even when the JSON itself is complete.
	partial := dial("tcp", tcp)
	frame, _ := json.Marshal(event{Type: "auth", Token: b})
	_, e = partial.Write(frame)
	check(t, e)
	read(partial, "")
	_, e = partial.Write([]byte{10})
	check(t, e)
	read(partial, "ready")
	partial.Close()
	pa, pb2, pc := stream(a), stream(b), stream(c)
	call("PUT", path, a, item, 200, nil)
	if v := read(pb2, "progress_updated"); v.Chapter != 12 || v.Version != 2 {
		t.Fatal(v)
	}
	read(pa, "")
	read(pc, "")
	t.Log("TCP delivered version 2 to B only")
	sub := func(key string) net.Conn {
		p := dial("udp", udp)
		json.NewEncoder(p).Encode(event{Type: "subscribe", Token: key})
		read(p, "subscribe")
		return p
	}
	ua, ub, uc := sub(a), sub(b), sub(c)
	json.NewEncoder(uc).Encode(event{Type: "unsubscribe", Token: c})
	read(uc, "unsubscribe")
	release := "admin/manga/after-rain/release"
	call("POST", release, a, nil, 403, nil)
	call("POST", release, admin, nil, 200, nil)
	for _, p := range []net.Conn{ua, ub} {
		if read(p, "new_chapter").Chapter != 21 {
			t.Fatal("release")
		}
	}
	read(uc, "")
	ub.Close()
	call("POST", release, admin, nil, 200, nil)
	read(ua, "new_chapter")
	t.Log("UDP two recipients, unsubscribe and closed socket passed")
	join := func(key, room string) *websocket.Conn {
		w, _, e := websocket.DefaultDialer.Dial("ws://"+api+"/ws?room="+room, http.Header{"Authorization": {"Bearer " + key}})
		check(t, e)
		t.Cleanup(func() { w.Close() })
		w.SetReadDeadline(time.Now().Add(3 * time.Second))
		var v event
		check(t, w.ReadJSON(&v))
		return w
	}
	x, y, z := join(a, "general"), join(c, "general"), join(b, "books")
	msg := event{Type: "chat", Room: "general", Text: "hello"}
	check(t, z.WriteJSON(msg))
	check(t, x.WriteJSON(msg))
	recv := func(w *websocket.Conn) {
		var v event
		check(t, w.ReadJSON(&v))
		if v.User != "alice" || v.Text != msg.Text {
			t.Fatal(v)
		}
	}
	recv(x)
	recv(y)
	y.Close()
	msg.Text = "still here"
	check(t, x.WriteJSON(msg))
	recv(x)
	z.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if _, _, e := z.ReadMessage(); e == nil {
		t.Fatal("room leak")
	}
	t.Log("WebSocket isolation and disconnect passed")
	// Concurrent requests must allocate distinct sequential versions.
	versions := make(chan int, 8)
	for i := range 8 {
		go func() {
			payload := fmt.Sprintf(`{"chapter":%d,"status":"reading"}`, i)
			req, _ := http.NewRequest("PUT", "http://"+api+"/api/"+path, bytes.NewBufferString(payload))
			req.Header.Set("Authorization", "Bearer "+a)
			r, e := client.Do(req)
			if e != nil {
				versions <- 0
				return
			}
			defer r.Body.Close()
			var v event
			json.NewDecoder(r.Body).Decode(&v)
			versions <- v.Version
		}()
	}
	seen := map[int]bool{}
	for range 8 {
		seen[<-versions] = true
	}
	dec := json.NewDecoder(pb2)
	pb2.SetReadDeadline(time.Now().Add(2 * time.Second))
	for i := 3; i <= 10; i++ {
		var v event
		check(t, dec.Decode(&v))
		if !seen[i] || v.Version != i {
			t.Fatal("version", v.Version, i)
		}
	}
	t.Log("8 concurrent saves produced ordered TCP versions 3 through 10")
	stopCat()
	now := time.Now()
	call("GET", "manga", a, nil, 503, nil)
	if time.Since(now) > 3*time.Second {
		t.Fatal("slow failure")
	}
	stopAPI()
	start("catalog", rpc)
	start("backend", api)
	a = login("alice", false)
	var rows []event
	call("GET", "library", a, nil, 200, &rows)
	if len(rows) != 1 || rows[0].Version != 10 {
		t.Fatal(rows)
	}
	var m pb.Manga
	call("GET", "manga/after-rain", a, nil, 200, &m)
	if m.TotalChapters != 22 {
		t.Fatal("catalog persistence")
	}
	t.Log("503 and both database restarts passed")
}
