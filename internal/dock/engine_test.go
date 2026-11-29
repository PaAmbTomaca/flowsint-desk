package dock

import "testing"

func TestRekey(t *testing.T) {
	m := map[string]string{"postgres:15-alpine": "sha256:a", "ghcr.io/x/y:latest": "sha256:b", "docker.io/library/redis:7": "sha256:c"}
	got := Rekey(m, []string{"docker.io/library/postgres:15-alpine", "ghcr.io/x/y:latest", "redis:7", "neo4j:5"})
	if got["docker.io/library/postgres:15-alpine"] != "sha256:a" || got["ghcr.io/x/y:latest"] != "sha256:b" || got["redis:7"] != "sha256:c" {
		t.Fatalf("no casa los nombres entre motores: %v", got)
	}
	if _, ok := got["neo4j:5"]; ok {
		t.Fatal("no debe inventar entradas")
	}
}
