// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package junos

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	netconfDelim10 = "]]>]]>"
	clientHelloXML = `<?xml version="1.0" encoding="UTF-8"?>` +
		`<hello xmlns="urn:ietf:params:xml:ns:netconf:base:1.0">` +
		`<capabilities><capability>urn:ietf:params:xml:ns:netconf:base:1.0</capability></capabilities>` +
		`</hello>]]>]]>`
)

// NetconfSession manages an SSH Port 830 NETCONF 1.0 session against Juniper Junos OS.
type NetconfSession struct {
	sshClient   *ssh.Client
	sshSession  *ssh.Session
	stdin       io.WriteCloser
	stdout      io.Reader
	ServerHello string
	msgID       atomic.Uint64
}

// DialNetconf establishes an SSH connection to host:port (optionally bound to local sourceIP, e.g. Loopback IP)
// and starts the "netconf" subsystem.
func DialNetconf(ctx context.Context, host string, port int, sourceIP, username, authType, secret string, timeout time.Duration) (*NetconfSession, error) {
	if port <= 0 {
		port = 830
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	var authMethods []ssh.AuthMethod
	if authType == "ssh_key" {
		signer, err := ssh.ParsePrivateKey([]byte(strings.TrimSpace(secret)))
		if err != nil {
			return nil, fmt.Errorf("parse SSH private key: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	} else {
		authMethods = append(authMethods,
			ssh.Password(secret),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				ans := make([]string, len(questions))
				for i := range questions {
					ans[i] = secret
				}
				return ans, nil
			}),
		)
	}

	sshCfg := &ssh.ClientConfig{
		User:            username,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // Internal management VRF / loopback NETCONF transport
		Timeout:         timeout,
	}

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := net.Dialer{Timeout: timeout}
	trimmedSrc := strings.TrimSpace(sourceIP)
	if trimmedSrc != "" {
		ip := net.ParseIP(trimmedSrc)
		if ip == nil {
			return nil, fmt.Errorf("invalid local source IP %q", trimmedSrc)
		}
		dialer.LocalAddr = &net.TCPAddr{IP: ip, Port: 0}
	}

	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if trimmedSrc != "" {
			return nil, fmt.Errorf("tcp dial %s (from source IP %s): %w", addr, trimmedSrc, err)
		}
		return nil, fmt.Errorf("tcp dial %s: %w", addr, err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	}

	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("ssh handshake %s: %w", addr, err)
	}
	client := ssh.NewClient(c, chans, reqs)

	sess, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("open ssh session: %w", err)
	}

	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		_ = client.Close()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		_ = client.Close()
		return nil, err
	}

	if err := sess.RequestSubsystem("netconf"); err != nil {
		_ = sess.Close()
		_ = client.Close()
		return nil, fmt.Errorf("request netconf subsystem: %w", err)
	}

	ns := &NetconfSession{
		sshClient:  client,
		sshSession: sess,
		stdin:      stdin,
		stdout:     stdout,
	}

	// Read server <hello> and send client <hello> (NETCONF 1.0 framing `]]>]]>`).
	helloReply, err := ns.readUntilDelim(ctx)
	if err != nil {
		_ = ns.Close()
		return nil, fmt.Errorf("read netconf server hello: %w", err)
	}
	ns.ServerHello = helloReply

	if _, err := ns.stdin.Write([]byte(clientHelloXML)); err != nil {
		_ = ns.Close()
		return nil, fmt.Errorf("send netconf client hello: %w", err)
	}

	return ns, nil
}

// ExecRPC sends an inner XML body wrapped in `<rpc message-id="N">...</rpc>]]>]]>` and returns the raw XML reply.
func (s *NetconfSession) ExecRPC(ctx context.Context, innerXML string) (string, error) {
	id := s.msgID.Add(1)
	payload := fmt.Sprintf(`<rpc message-id="%d" xmlns="urn:ietf:params:xml:ns:netconf:base:1.0">%s</rpc>%s`,
		id, innerXML, netconfDelim10)

	errCh := make(chan error, 1)
	go func() {
		_, wErr := s.stdin.Write([]byte(payload))
		errCh <- wErr
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case err := <-errCh:
		if err != nil {
			return "", fmt.Errorf("write netconf rpc: %w", err)
		}
	}

	reply, err := s.readUntilDelim(ctx)
	if err != nil {
		return "", err
	}
	if rpcErr := checkRPCErrors(reply); rpcErr != nil {
		return reply, rpcErr
	}
	return reply, nil
}

func (s *NetconfSession) readUntilDelim(ctx context.Context) (string, error) {
	type readResult struct {
		data string
		err  error
	}
	ch := make(chan readResult, 1)
	go func() {
		var buf bytes.Buffer
		tmp := make([]byte, 8192)
		delimBytes := []byte(netconfDelim10)
		for {
			n, err := s.stdout.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if idx := bytes.Index(buf.Bytes(), delimBytes); idx >= 0 {
					msg := string(buf.Bytes()[:idx])
					ch <- readResult{data: msg}
					return
				}
			}
			if err != nil {
				ch <- readResult{err: fmt.Errorf("read netconf frame: %w", err)}
				return
			}
		}
	}()

	select {
	case <-ctx.Done():
		_ = s.sshClient.Close()
		return "", ctx.Err()
	case res := <-ch:
		return res.data, res.err
	}
}

func checkRPCErrors(xmlReply string) error {
	// Ignore <error-severity>warning</error-severity>; fail on <rpc-error> containing error severity or missing <ok/> where error-message exists.
	lower := strings.ToLower(xmlReply)
	if !strings.Contains(lower, "<rpc-error") {
		return nil
	}
	// Split on <rpc-error and inspect each block.
	blocks := strings.Split(xmlReply, "<rpc-error")
	var errs []string
	for _, b := range blocks[1:] {
		if strings.Contains(strings.ToLower(b), "<error-severity>warning</error-severity>") {
			continue
		}
		msg := extractXMLTagText(b, "error-message")
		path := extractXMLTagText(b, "error-path")
		if msg == "" {
			msg = "unspecified Junos NETCONF rpc-error"
		}
		if path != "" {
			errs = append(errs, fmt.Sprintf("%s (path: %s)", strings.TrimSpace(msg), strings.TrimSpace(path)))
		} else {
			errs = append(errs, strings.TrimSpace(msg))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("junos rpc error: %s", strings.Join(errs, "; "))
	}
	return nil
}

func extractXMLTagText(xmlStr, tag string) string {
	openTag := "<" + tag
	start := strings.Index(xmlStr, openTag)
	if start < 0 {
		return ""
	}
	gt := strings.Index(xmlStr[start:], ">")
	if gt < 0 {
		return ""
	}
	contentStart := start + gt + 1
	closeTag := "</" + tag + ">"
	end := strings.Index(xmlStr[contentStart:], closeTag)
	if end < 0 {
		return ""
	}
	return xmlStr[contentStart : contentStart+end]
}

// Close sends close-session best-effort and closes underlying SSH session and TCP connection.
func (s *NetconfSession) Close() error {
	if s.stdin != nil {
		_, _ = s.stdin.Write([]byte(`<rpc message-id="999999"><close-session/></rpc>]]>]]>`))
		_ = s.stdin.Close()
	}
	if s.sshSession != nil {
		_ = s.sshSession.Close()
	}
	if s.sshClient != nil {
		return s.sshClient.Close()
	}
	return nil
}
