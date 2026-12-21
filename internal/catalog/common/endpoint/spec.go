package endpoint

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Connector is the connector image and its config.
type Connector[C any] struct {
	Image  string `yaml:"image"`
	Config C      `yaml:"config"`
}

// ConnectorSpec wraps the connector under the "connector" key, as in endpoint.connector.
type ConnectorSpec[C any] struct {
	Connector Connector[C] `yaml:"connector"`
}

// SSHForwarding identifies the SSH server tunneling the connection to the endpoint, and how its host key is verified.
type SSHForwarding struct {
	SSHEndpoint             string `yaml:"sshEndpoint" validate:"input" credentials:"password" description:"Endpoint of the SSH server, in the form ssh://user@hostname[:port]. The plan rejects a password in it, such as user:password@, as state and logs would hold it in plain text: authenticate with private_key. A password found in the live value shows as ***."`
	PrivateKey              string `yaml:"privateKey" description:"Private key used to connect to the SSH server. Write-only."`
	KnownHosts              string `yaml:"knownHosts,omitempty" validate:"input" description:"Host keys of the SSH server the connector verifies it against, in OpenSSH known_hosts format, one per line, as ssh-keyscan prints them (e.g., '[bastion.example.com]:2222 ssh-ed25519 AAAA...'). Set either known_hosts or skip_host_key_verification."`
	SkipHostKeyVerification bool   `yaml:"skipHostKeyVerification,omitempty" validate:"input" description:"Connects without verifying the host key of the SSH server, which leaves the connection open to man-in-the-middle attacks. Set either known_hosts or skip_host_key_verification."`
}

// Validate requires either known_hosts or skip_host_key_verification on a tunnel with an SSH endpoint, as the connectors
// do: they skip a tunnel without one. A set known_hosts needs host key entries, even beside skip_host_key_verification.
func (forwarding SSHForwarding) Validate() error {
	if forwarding.SSHEndpoint == "" {
		return nil
	}

	// The connectors read a blank known_hosts as unset. Only an empty one counts as unset here, so the plan rejects a
	// blank one instead of publishing a value that verifies nothing beside skip_host_key_verification.
	var hasKnownHosts bool = forwarding.KnownHosts != ""

	if hasKnownHosts {
		if err := validateKnownHosts(forwarding.KnownHosts); err != nil {
			return err
		}
	}

	if hasKnownHosts && forwarding.SkipHostKeyVerification {
		return errors.New("known_hosts and skip_host_key_verification are both set. Keep known_hosts to verify the SSH server, or remove it to connect without verification")
	}

	if !hasKnownHosts && !forwarding.SkipHostKeyVerification {
		return errors.New("set known_hosts to the host keys of the SSH server, as printed by 'ssh-keyscan -p <port> <host>', or skip_host_key_verification = true to connect without verifying the server")
	}

	return nil
}

// validateKnownHosts requires every line to be a known_hosts entry, a comment or blank, with at least one entry.
func validateKnownHosts(content string) error {
	var entries int

	for index, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// The connectors parse only the columns of an entry, so text after them never makes it invalid.
		var columns int = 3
		var fields []string = strings.Fields(line)

		if strings.HasPrefix(fields[0], "@") {
			columns = 4
		}

		if len(fields) > columns {
			fields = fields[:columns]
		}

		if _, _, _, _, _, err := ssh.ParseKnownHosts([]byte(strings.Join(fields, " "))); err != nil {
			return fmt.Errorf("known_hosts line %d is not a known_hosts entry ('[host]:port key-type base64-key', as printed by ssh-keyscan): %w", index+1, err)
		}

		entries++
	}

	if entries == 0 {
		return errors.New("known_hosts has no host key entries, only comments or blank lines. Set it to the output of ssh-keyscan, or remove it")
	}

	return nil
}

// NetworkTunnel connects to the endpoint through an SSH server acting as a bastion host.
type NetworkTunnel struct {
	SSHForwarding *SSHForwarding `yaml:"sshForwarding,omitempty" description:"SSH server tunneling the connection to the endpoint."`
}
