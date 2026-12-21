package endpoint

import (
	"strings"
	"testing"
)

func TestValidateRequiresOneHostKeySetting(test *testing.T) {
	var sshEndpoint string = "ssh://ec2-user@ec2-123-4-567-89.compute-1.amazonaws.com:2222"
	var knownHosts string = "[ec2-123-4-567-89.compute-1.amazonaws.com]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEIRMIiR7cvQDlXGmb8M79e91E+1/N1D4H4K3nTcdJG3"

	expectations := map[string]struct {
		forwarding SSHForwarding
		wantErr    string
	}{
		"known hosts":                    {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: knownHosts}},
		"known hosts, verification kept": {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: knownHosts, SkipHostKeyVerification: false}},
		"skipped verification":           {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, SkipHostKeyVerification: true}},
		"skipped, blank known hosts":     {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: " \n", SkipHostKeyVerification: true}, wantErr: "no host key entries"},
		"skipped, newline known hosts":   {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: "\n", SkipHostKeyVerification: true}, wantErr: "no host key entries"},
		"skipped, comment known hosts":   {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: "# bastion", SkipHostKeyVerification: true}, wantErr: "no host key entries"},
		"skipped, empty known hosts":     {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: "", SkipHostKeyVerification: true}},
		"neither":                        {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint}, wantErr: "set known_hosts"},
		"blank known hosts":              {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: " \n"}, wantErr: "no host key entries"},
		"both":                           {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: knownHosts, SkipHostKeyVerification: true}, wantErr: "are both set"},
		"skipped, invalid known hosts":   {forwarding: SSHForwarding{SSHEndpoint: sshEndpoint, KnownHosts: "ec2-123-4-567-89.compute-1.amazonaws.com", SkipHostKeyVerification: true}, wantErr: "known_hosts line 1"},
		"no SSH endpoint":                {forwarding: SSHForwarding{}},
		"no SSH endpoint, both":          {forwarding: SSHForwarding{KnownHosts: knownHosts, SkipHostKeyVerification: true}},
	}

	for name, expectation := range expectations {
		var err error = expectation.forwarding.Validate()

		if expectation.wantErr == "" && err != nil {
			test.Errorf("%s: Validate() = %v, want no error", name, err)
		}

		if expectation.wantErr != "" && (err == nil || !strings.Contains(err.Error(), expectation.wantErr)) {
			test.Errorf("%s: Validate() = %v, want an error containing %q", name, err, expectation.wantErr)
		}
	}
}

func TestValidateRequiresKnownHostsEntries(test *testing.T) {
	var hostKey string = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEIRMIiR7cvQDlXGmb8M79e91E+1/N1D4H4K3nTcdJG3"
	var entry string = "[ec2-123-4-567-89.compute-1.amazonaws.com]:2222 " + hostKey

	expectations := map[string]struct {
		knownHosts string
		wantErr    string
	}{
		"entry":                    {knownHosts: entry + "\n"},
		"comments and blank lines": {knownHosts: "# bastion\n\n" + entry + "\n"},
		"trailing comment words":   {knownHosts: entry + " added by ops"},
		"several hosts":            {knownHosts: "ec2-123-4-567-89.compute-1.amazonaws.com,123.4.567.89 " + hostKey},
		"hashed host":              {knownHosts: "|1|c+y45sb583dDknzckooiyPxlxAw=|ek+m18jk2m0fliwdpMBWQpOK0nY= " + hostKey},
		"cert authority":           {knownHosts: "@cert-authority *.compute-1.amazonaws.com " + hostKey},
		"cert authority comment":   {knownHosts: "@cert-authority *.compute-1.amazonaws.com " + hostKey + " added by ops"},
		"only comments":            {knownHosts: "# bastion\n# nothing else\n", wantErr: "only comments or blank lines"},
		"only blank lines":         {knownHosts: " \n\t\n", wantErr: "only comments or blank lines"},
		"host without key":         {knownHosts: entry + "\nec2-123-4-567-89.compute-1.amazonaws.com\n", wantErr: "known_hosts line 2"},
		"invalid key":              {knownHosts: "ec2-123-4-567-89.compute-1.amazonaws.com ssh-ed25519 notbase64", wantErr: "known_hosts line 1"},
		"truncated key":            {knownHosts: "ec2-123-4-567-89.compute-1.amazonaws.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample", wantErr: "known_hosts line 1"},
	}

	for name, expectation := range expectations {
		var err error = SSHForwarding{SSHEndpoint: "ssh://ec2-user@ec2-123-4-567-89.compute-1.amazonaws.com:2222", KnownHosts: expectation.knownHosts}.Validate()

		if expectation.wantErr == "" && err != nil {
			test.Errorf("%s: Validate() = %v, want no error", name, err)
		}

		if expectation.wantErr != "" && (err == nil || !strings.Contains(err.Error(), expectation.wantErr)) {
			test.Errorf("%s: Validate() = %v, want an error containing %q", name, err, expectation.wantErr)
		}
	}
}
