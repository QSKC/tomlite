package tomlite

import (
	"reflect"
	"testing"
	"time"
)

type Config struct {
	Title    string         `toml:"title"`
	Owner    Owner          `toml:"owner"`
	Servers  Servers        `toml:"servers"`
	Clients  []Client       `toml:"clients"`
	Ports    []int          `toml:"ports"`
	Settings map[string]int `toml:"settings"`
	Created  time.Time      `toml:"created"`
}

type Owner struct {
	Name string `toml:"name"`
	DOB  string `toml:"dob"`
}

type Servers struct {
	Alpha Server `toml:"alpha"`
	Beta  Server `toml:"beta"`
}

type Server struct {
	IP   string `toml:"ip"`
	Role string `toml:"role"`
}

type Client struct {
	Host string   `toml:"host"`
	Tags []string `toml:"tags"`
}

func TestRoundtrip(t *testing.T) {
	src := `
			title = "TOML Example"
		created = 2024-01-15T10:30:00Z
		ports = [8000, 8001, 8002]

		[owner]
		name = "Tom Preston-Werner"
		dob = "1979-05-27T07:32:00Z"

		[servers.alpha]
		ip = "10.0.0.1"
		role = "frontend"

		[servers.beta]
		ip = "10.0.0.2"
		role = "backend"

		[settings]
		retries = 3
		timeout = 30

		[[clients]]
		host = "client1"
		tags = ["a", "b"]

		[[clients]]
		host = "client2"
		tags = ["c"]
	`
	var c Config
	if err := Unmarshal([]byte(src), &c); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if c.Title != "TOML Example" {
		t.Errorf("title = %q", c.Title)
	}
	if c.Owner.Name != "Tom Preston-Werner" {
		t.Errorf("owner.name = %q", c.Owner.Name)
	}
	if c.Servers.Alpha.IP != "10.0.0.1" {
		t.Errorf("servers.alpha.ip = %q", c.Servers.Alpha.IP)
	}
	if len(c.Clients) != 2 || c.Clients[0].Host != "client1" {
		t.Errorf("clients = %+v", c.Clients)
	}
	if !reflect.DeepEqual(c.Ports, []int{8000, 8001, 8002}) {
		t.Errorf("ports = %v", c.Ports)
	}
	if c.Settings["retries"] != 3 {
		t.Errorf("settings.retries = %d", c.Settings["retries"])
	}
	if c.Created.Year() != 2024 {
		t.Errorf("created = %v", c.Created)
	}

	// Round-trip
	out, err := Marshal(&c)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var c2 Config
	if err := Unmarshal(out, &c2); err != nil {
		t.Fatalf("unmarshal roundtrip: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(c, c2) {
		t.Errorf("roundtrip mismatch\n%s", out)
	}
}

func TestInlineTablesAndArrays(t *testing.T) {
	src := `
point = { x = 1, y = 2 }
names = ["alice", "bob"]
mixed = [[1, 2], [3, 4]]
`
	var m map[string]any
	if err := Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	if m["names"].([]any)[0] != "alice" {
		t.Errorf("names = %v", m["names"])
	}
}
