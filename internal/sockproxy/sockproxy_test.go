package sockproxy

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

const fakeID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// daemon de mentira: responde a todo y anota lo que le llega
func fakeDaemon(t *testing.T, sock string, seen *[]string) {
	t.Helper()
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/containers/create") {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "projectdiscovery") {
				t.Errorf("el cuerpo de create no llegó entero al daemon: %q", b)
			}
			// el proxy debe haber endurecido el contenedor
			for _, quiere := range []string{`"CapDrop":["ALL"]`, `"SecurityOpt":["no-new-privileges"]`, `"Memory":1073741824`, `"PidsLimit":256`, `"NetworkMode":"bridge"`} {
				if !strings.Contains(string(b), quiere) {
					t.Errorf("falta %s en el create que llega al daemon: %s", quiere, b)
				}
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"` + fakeID + `","Warnings":[]}`))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
}

func client(sock string) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}}
}

func do(t *testing.T, c *http.Client, method, path, body string) int {
	t.Helper()
	req, _ := http.NewRequest(method, "http://docker"+path, strings.NewReader(body))
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)
	return resp.StatusCode
}

func TestFlujoDeEnricherPermitidoYLoDemasNo(t *testing.T) {
	d := t.TempDir()
	up, px := filepath.Join(d, "real.sock"), filepath.Join(d, "proxy.sock")
	var seen []string
	fakeDaemon(t, up, &seen)
	var denegados []string
	p, err := Start(px, up, false, Limits{MemoryBytes: 1 << 30, Pids: 256}, func(s string) { denegados = append(denegados, s) })
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	c := client(px)

	// lo que hace dockertool.py: ping, version, pull, inspect, create, start, wait, logs, delete
	okCreate := `{"Image":"projectdiscovery/subfinder:latest","Cmd":["-d","sonda.example"],"HostConfig":{"NetworkMode":"bridge","Binds":[]}}`
	permitidos := [][3]string{
		{"GET", "/_ping", ""},
		{"GET", "/v1.43/version", ""},
		{"POST", "/v1.43/images/create?fromImage=projectdiscovery%2Fsubfinder&tag=latest", ""},
		{"GET", "/v1.43/images/projectdiscovery/subfinder:latest/json", ""},
		{"POST", "/v1.43/containers/create", okCreate},
		{"POST", "/v1.43/containers/" + fakeID + "/start", ""},
		{"POST", "/v1.43/containers/" + fakeID + "/wait", ""},
		{"GET", "/v1.43/containers/" + fakeID + "/logs", ""},
		{"GET", "/v1.43/containers/" + fakeID[:12] + "/json", ""},
		{"DELETE", "/v1.43/containers/" + fakeID, ""},
	}
	for _, r := range permitidos {
		if code := do(t, c, r[0], r[1], r[2]); code >= 400 {
			t.Errorf("debería permitirse %s %s → %d", r[0], r[1], code)
		}
	}
	antes := len(seen)
	denegar := [][3]string{
		// leer el home del usuario
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"Binds":["/home/pollo:/host"]}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"Mounts":[{"Type":"bind","Source":"/","Target":"/host"}]}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"VolumesFrom":["flowsint-desk-postgres"]}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"Privileged":true}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"NetworkMode":"container:flowsint-desk-postgres"}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"NetworkMode":"host"}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"PidMode":"host"}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"CapAdd":["SYS_ADMIN"]}}`},
		{"POST", "/v1.43/containers/create", `no es json`},
		// publicar puertos (saltaría el "solo loopback") o entrar en la red del stack
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"PortBindings":{"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"8099"}]}}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"PublishAllPorts":true}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","NetworkingConfig":{"EndpointsConfig":{"flowsint-desk-net":{}}}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"RestartPolicy":{"Name":"always"}}}`},
		// una opción que el proxy no conoce se deniega por defecto
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"OpcionDelFuturo":"x"}}`},
		{"POST", "/v1.43/containers/create", `{"Image":"alpine","HostConfig":{"DeviceCgroupRules":["a *:* rwm"]}}`},
		// rutas con trucos
		{"GET", "/v1.43/images/x%2F..%2F..%2Fcontainers%2Fjson/json", ""},
		{"GET", "/v1.43/containers/../volumes", ""},
		// espiar o tocar los contenedores de las BD (no creados por el proxy)
		{"GET", "/v1.43/containers/flowsint-desk-postgres/json", ""},
		{"GET", "/v1.43/containers/flowsint-desk-neo4j/logs", ""},
		{"DELETE", "/v1.43/containers/flowsint-desk-postgres", ""},
		{"POST", "/v1.43/containers/flowsint-desk-postgres/exec", ""},
		{"POST", "/v1.43/containers/" + fakeID + "/exec", ""},
		{"GET", "/v1.43/containers/" + fakeID + "/archive", ""},
		// todo lo demás
		{"GET", "/v1.43/containers/json", ""},
		{"GET", "/v1.43/volumes", ""},
		{"POST", "/v1.43/volumes/create", ""},
		{"GET", "/v1.43/images/json", ""},
		{"POST", "/v1.43/images/create?fromSrc=-", ""},
		{"POST", "/v1.43/build", ""},
		{"GET", "/v1.43/info", ""},
		{"GET", "/v1.43/secrets", ""},
	}
	for _, r := range denegar {
		if code := do(t, c, r[0], r[1], r[2]); code != http.StatusForbidden {
			t.Errorf("debería DENEGARSE %s %s %s → %d", r[0], r[1], r[2], code)
		}
	}
	if len(seen) != antes {
		t.Errorf("peticiones denegadas llegaron al daemon: %v", seen[antes:])
	}
	if len(denegados) != len(denegar) {
		t.Errorf("se esperaban %d líneas de denegación, hay %d", len(denegar), len(denegados))
	}
	for _, l := range denegados {
		if strings.Contains(l, "/home/pollo") {
			t.Error("el log de denegaciones no debe incluir cuerpos")
		}
	}
}

func TestModoNoDeniegaTodo(t *testing.T) {
	d := t.TempDir()
	up, px := filepath.Join(d, "real.sock"), filepath.Join(d, "proxy.sock")
	var seen []string
	fakeDaemon(t, up, &seen)
	p, err := Start(px, up, true, Limits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if code := do(t, client(px), "GET", "/_ping", ""); code != http.StatusForbidden {
		t.Fatalf("modo no: /_ping → %d", code)
	}
	if len(seen) != 0 {
		t.Fatal("en modo no, nada debe llegar al daemon")
	}
}

func TestValidMode(t *testing.T) {
	for _, m := range []string{ModeFiltered, ModeDirect, ModeOff} {
		if !ValidMode(m) {
			t.Errorf("%q debería valer", m)
		}
	}
	if ValidMode("") || ValidMode("abierto") {
		t.Error("modos desconocidos no valen")
	}
}

func TestHardenRespetaLimitesPropiosYNoInventaSiCero(t *testing.T) {
	out, err := harden([]byte(`{"Image":"x","HostConfig":{"Memory":123}}`), Limits{MemoryBytes: 999, Pids: 0})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"Memory":123`) || strings.Contains(string(out), "PidsLimit") {
		t.Fatalf("harden = %s", out)
	}
	out, _ = harden([]byte(`{"Image":"x"}`), Limits{})
	if !strings.Contains(string(out), `"CapDrop":["ALL"]`) || strings.Contains(string(out), `"Memory"`) {
		t.Fatalf("sin HostConfig: %s", out)
	}
}

// El proxy y el motor deben leer lo mismo: claves repetidas o en otra caja
// harían que se validase una cosa y se aplicase otra.
func TestCreateRechazaClavesAmbiguas(t *testing.T) {
	malos := []string{
		`{"Image":"a","HostConfig":{"Binds":["/home/u:/host"]},"HOSTCONFIG":null}`,
		`{"Image":"a","hostconfig":null}`,
		`{"Image":"a","hostconfig":{"CapDrop":[]}}`,
		`{"Image":"a","HostConfig":{},"HostConfig":{"Binds":["/:/h"]}}`,
		`{"Image":"a","HostConfig":{"PortBindings":{"80/tcp":[{"HostPort":"80"}]},"PortBindings":{}}}`,
		`{"Image":"a","HostConfig":{"Memory":1,"memory":-1}}`,
		`{"Image":"a","NetworkingConfig":{"EndpointsConfig":{"flowsint-desk-net":{}}},"NETWORKINGCONFIG":{"EndpointsConfig":null}}`,
		`{"Image":"a","networkingconfig":{"EndpointsConfig":{"flowsint-desk-net":{}}}}`,
		`{"Image":"a","HostConfig":{"LogConfig":{"Type":"journald"}}}`,
		`{"Image":"a","HostConfig":{"LogConfig":{"Type":"syslog","Config":{"syslog-address":"udp://1.2.3.4:514"}}}}`,
		`{"Image":"a","HostConfig":{"binds":["/home/u:/host"]}}`,
		`{"Image":"a"} {"HostConfig":{}}`,
	}
	for _, b := range malos {
		if checkCreate([]byte(b)) == "" {
			t.Errorf("debía rechazarse: %s", b)
		}
	}
	buenos := []string{
		`{"Image":"a","Cmd":["-d","x"],"Env":["A=1","a=2"],"HostConfig":{"NetworkMode":"bridge","AutoRemove":true,"LogConfig":{"Type":"json-file","Config":{}}}}`,
		`{"Image":"a","HostConfig":null}`,
	}
	for _, b := range buenos {
		if r := checkCreate([]byte(b)); r != "" {
			t.Errorf("debía aceptarse (%s): %s", r, b)
		}
	}
}

func TestHardenSoloReenviaLoPermitidoYTopaLimites(t *testing.T) {
	lim := Limits{MemoryBytes: 1000, Pids: 50}
	hc := func(body string) map[string]json.RawMessage {
		t.Helper()
		out, err := harden([]byte(body), lim)
		if err != nil {
			t.Fatal(err)
		}
		if r := checkHardened(out); r != "" {
			t.Fatalf("lo endurecido no pasa su propia validación: %s", r)
		}
		var c struct{ HostConfig map[string]json.RawMessage }
		if err := json.Unmarshal(out, &c); err != nil {
			t.Fatal(err)
		}
		return c.HostConfig
	}
	// "sin límite" o por encima del tope: se impone el tope
	for _, b := range []string{
		`{"Image":"a","HostConfig":{"Memory":-1,"PidsLimit":-1}}`,
		`{"Image":"a","HostConfig":{"Memory":0,"PidsLimit":0}}`,
		`{"Image":"a","HostConfig":{"Memory":999999,"PidsLimit":9999}}`,
		`{"Image":"a","HostConfig":{"Memory":"mucho"}}`,
		`{"Image":"a"}`,
	} {
		h := hc(b)
		if string(h["Memory"]) != "1000" || string(h["PidsLimit"]) != "50" {
			t.Errorf("%s -> Memory=%s PidsLimit=%s", b, h["Memory"], h["PidsLimit"])
		}
	}
	// por debajo del tope: se respeta
	if h := hc(`{"Image":"a","HostConfig":{"Memory":10,"PidsLimit":5}}`); string(h["Memory"]) != "10" || string(h["PidsLimit"]) != "5" {
		t.Errorf("un límite propio más bajo debe respetarse: %v", h)
	}
	// las claves fuera de la lista (vacías) no se reenvían; las forzadas, sí
	h := hc(`{"Image":"a","HostConfig":{"MaskedPaths":[],"ReadonlyPaths":[],"Binds":null,"capdrop":[],"NetworkMode":"bridge"}}`)
	for _, k := range []string{"MaskedPaths", "ReadonlyPaths", "Binds", "capdrop"} {
		if _, ok := h[k]; ok {
			t.Errorf("%s no debía reenviarse", k)
		}
	}
	if string(h["CapDrop"]) != `["ALL"]` || string(h["Privileged"]) != "false" || string(h["NetworkMode"]) != `"bridge"` {
		t.Errorf("endurecido incorrecto: %v", h)
	}
}

func TestOldAPI(t *testing.T) {
	for v, viejo := range map[string]bool{"/v1.23": true, "/v1.12": true, "/v0.9": true, "/v1.24": false, "/v1.43": false, "/v2.0": false} {
		if oldAPI(v) != viejo {
			t.Errorf("oldAPI(%s) != %v", v, viejo)
		}
	}
}
