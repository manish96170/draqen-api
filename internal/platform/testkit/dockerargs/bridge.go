package dockerargs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os/exec"
	"strings"
)

// Bridge joins the throwaway Postgres container that publishes hostPort ("127.0.0.1:NNNN" or "NNNN") to a private user-defined network, so a
// sidecar (PgBouncer) can reach it by container name. Postgres is published on 127.0.0.1 only, which a sidecar cannot reach through
// host.docker.internal on Linux CI. It returns the network name, the Postgres container name and a cleanup that disconnects and removes only
// the network it created (never a prune). Start the sidecar with `--network <network>`, DB_HOST=<container>, DB_PORT=5432.
func Bridge(hostPort, prefix string) (network, container string, cleanup func(), err error) {
	port := hostPort
	if _, p, e := net.SplitHostPort(hostPort); e == nil {
		port = p
	}
	out, err := exec.Command("docker", "ps", "--filter", "publish="+port, "--format", "{{.Names}}").Output() //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	if err != nil {
		return "", "", nil, err
	}
	names := strings.Fields(string(out))
	if len(names) != 1 {
		return "", "", nil, errors.New("dockerargs: expected exactly one container publishing port " + port)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	network = prefix + "net-" + hex.EncodeToString(b)
	if out, err := exec.Command("docker", "network", "create", "--label", LabelKey+"=1", network).CombinedOutput(); err != nil { //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
		return "", "", nil, errors.New("dockerargs: cannot create network: " + strings.TrimSpace(string(out)))
	}
	cleanup = func() {
		_ = exec.Command("docker", "network", "disconnect", "-f", network, names[0]).Run() //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
		_ = exec.Command("docker", "network", "rm", network).Run()                         //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	}
	if out, err := exec.Command("docker", "network", "connect", network, names[0]).CombinedOutput(); err != nil { //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
		cleanup()
		return "", "", nil, errors.New("dockerargs: cannot connect network: " + strings.TrimSpace(string(out)))
	}
	return network, names[0], cleanup, nil
}
