#!/bin/sh
# Mutation check of F20-U05: every guard of internal/integrations/safehttp is removed in turn and the named test must
# print "--- FAIL". Run from the repository root; files are restored after each mutation, also on interrupt.
# The baseline must be green first. A mutation that is not killed (or does not compile, or panics) exits 1.
set -u
P=internal/integrations/safehttp
go test -count=1 "./$P/" >/dev/null 2>&1 || { echo "baseline is not green"; exit 2; }
W=$(mktemp -d "${TMPDIR:-/tmp}/f20u05mut.XXXXXX") || exit 2
trap 'rm -rf "$W"; exit 130' INT TERM
python3 -u - "$P" <<'PY'
import subprocess, sys, shutil
P = sys.argv[1]
# (name, file, old, new, test that must fail)
M = [
 ("no pin: dial the name, not the vetted address", "service_dialer.go", "net.JoinHostPort(a.Unmap().String(), port)", "net.JoinHostPort(norm+a.String()[:0], port)", "TestDialPinsResolvedAddress"),
 ("resolved addresses not vetted", "service_dialer.go", "if err := d.policy.CheckIP(a); err != nil {\n\t\t\treturn nil, err\n\t\t}", "_ = a", "TestDialRebindingSecondAnswerPrivateIsBlocked"),
 ("only the first answer vetted", "service_dialer.go", "for _, a := range addrs {\n\t\tif err := d.policy", "for _, a := range addrs[:1] {\n\t\tif err := d.policy", "TestDialMixedAnswerBlocksTheWholeName"),
 ("dialer port allow-list removed", "service_dialer.go", "err != nil || !d.ports[port] {\n\t\treturn nil, blocked(\"bad address or port\")", "err != nil {\n\t\treturn nil, blocked(\"bad address or port\")", "TestDialRefusals"),
 ("dialer network not restricted", "service_dialer.go", "network != \"tcp\" && network != \"tcp4\" && network != \"tcp6\"", "false", "TestDialRefusals"),
 ("socket-level Control removed", "service_dialer.go", "Control: d.control}", "}", "TestDefaultDialerControlBlocksLoopbackSocket"),
 ("control does not vet the peer", "service_dialer.go", "return d.policy.CheckIP(ip)\n}", "_ = ip\n\treturn nil\n}", "TestControlRecheckAtSocketLevel"),
 ("redirect to another host allowed", "service_redirect.go", "host != first ||", "host != first && false ||", "TestRedirectToPrivateTargetIsBlocked"),
 ("redirect port not compared", "service_redirect.go", "|| portOf(req.URL) != portOf(via[0].URL)", "", "TestRedirectToAnotherAllowedPortIsBlocked"),

 ("four redirects allowed", "service_redirect.go", "len(via) > maxRedirects", "len(via) > maxRedirects+1", "TestAtMostThreeRedirects"),
 ("http scheme accepted", "service_host.go", "u.Scheme != \"https\" ||", "u.Scheme != \"https\" && u.Scheme != \"http\" ||", "TestCheckURLRejects"),
 ("userinfo accepted", "service_host.go", "case u.User != nil:", "case false:", "TestCheckURLRejects"),
 ("port allow-list removed", "service_host.go", "case !ports[portOf(u)]:", "case false:", "TestCheckURLRejects"),
 ("numeric IPv4 forms accepted", "service_host.go", "if numeric(labels[len(labels)-1]) {", "if false {", "TestCheckHostBlocksEveryForm"),
 ("label characters not restricted", "service_host.go", "if !ldh(l) {", "if false && !ldh(l) {", "TestCheckHostBlocksEveryForm"),
 ("localhost name accepted", "service_host.go", "h == \"localhost\" || strings.HasSuffix(h, \".localhost\")", "false", "TestCheckHostBlocksEveryForm"),
 ("zone identifier accepted by classify", "service_host.go", "h == \"\" || strings.Contains(h, \"%\")", "h == \"\"", "TestClassifyHostRefusesZones"),
 ("host override accepted", "service_client.go", "!strings.EqualFold(req.Host, req.URL.Host)", "false && !strings.EqualFold(req.Host, req.URL.Host)", "TestDoRefusesBeforeAnyDial"),
 ("loopback and link-local not denied", "service_ssrf.go", "case contains(hardDeny, ip):\n\t\treturn blocked(\"reserved address\")", "case false:", "TestCheckHostBlocksEveryForm"),
 ("private ranges not denied", "service_ssrf.go", "if contains(p.allow, ip) {\n\t\t\treturn nil\n\t\t}\n\t\treturn blocked(\"private address\")", "return nil", "TestCheckHostBlocksEveryForm"),
 ("allow-list wins over the hard deny", "service_ssrf.go", "case contains(hardDeny, ip):", "case contains(hardDeny, ip) && !contains(p.allow, ip):", "TestWholeULAAllowListStillBlocksMetadataV6"),

 ("IPv4-mapped IPv6 not unmapped", "service_ssrf.go", "ip = ip.Unmap()", "", "TestAllowListUnblocksOnlyRFC1918AndULA"),
 ("IPv6 tunnel prefixes accepted", "service_ssrf.go", "v6Global.Contains(ip) && !contains(v6Tunnel, ip)", "v6Global.Contains(ip)", "TestCheckHostBlocksEveryForm"),
 ("IPv6 default allow", "service_ssrf.go", "case v6Global.Contains(ip) && !contains(v6Tunnel, ip):\n\t\treturn nil\n\t}", "default:\n\t\treturn nil\n\t}", "TestCheckHostBlocksEveryForm"),
 ("allow-list may name any range", "service_ssrf.go", "!within(pf, unblockable) ||", "false ||", "TestAllowListRefusesNonPrivateRanges"),
 ("allow-list may name denied ranges", "service_ssrf.go", "|| within(pf, hardDeny)", "", "TestAllowListRefusesNonPrivateRanges"),
 ("system pool dropped", "service_ca.go", "pool := base.Clone()", "pool := x509.NewCertPool()\n\t_ = base", "TestPoolWithCAAppendsToSystemPool"),
 ("system pool modified in place", "service_ca.go", "pool := base.Clone()", "pool := base", "TestPoolWithCAAppendsToSystemPool"),

 ("TLS errors not typed", "service_tls.go", "return nil, fmt.Errorf(\"%w: %s\", ErrTLSFailed, tlsReason(err))", "return nil, fmt.Errorf(\"%s\", tlsReason(err))", "TestCustomCAWorksAndSystemPoolAloneFails"),
 ("TLS floor removed", "service_client.go", "MinVersion: tls.VersionTLS12,", "", "TestTLSConfigFloor"),
 ("environment proxy honoured", "service_client.go", "DialContext: d.DialContext,", "Proxy: http.ProxyFromEnvironment, DialContext: d.DialContext,", "TestTLSConfigFloor"),
 ("timeout above 10 s accepted", "service_client.go", "timeout < 0 || timeout > maxTimeout", "timeout < 0", "TestTimeoutIsAtMostTenSeconds"),
 ("timeout not applied", "service_client.go", "Transport: tr, Timeout: timeout,", "Transport: tr,", "TestTimeoutIsAtMostTenSeconds"),
 ("response cap not applied", "service_client.go", "resp.Body = limitBody(resp.Body, MaxResponseBytes)", "", "TestResponseCapBoundary"),
 ("declared length not checked", "service_client.go", "hasBody(req.Method, resp.StatusCode) && resp.ContentLength > MaxResponseBytes", "false", "TestResponseCapRefusesDeclaredLengthEarly"),
 ("cap off by one", "service_body.go", "if int64(n) > l.left {", "if int64(n) > l.left+1 {", "TestLimitBodyStopsReading"),

 ("Retry-After ignored", "service_client.go", "if err := c.rg.check(host); err != nil {", "if err := error(nil); err != nil {", "TestClientHonoursRetryAfterWithoutSending"),
 ("Retry-After boundary instant blocked", "service_retry.go", "if now.Before(u) {\n\t\t\treturn &RetryAfterError", "if !now.After(u) {\n\t\t\treturn &RetryAfterError", "TestRetryGateBoundarySecond"),
 ("Retry-After not noted", "service_retry.go", "if !ok || d == 0 {", "if true || !ok || d == 0 {", "TestRetryGateBoundarySecond"),
 ("Retry-After uncapped", "service_retry.go", "return MaxRetryAfter, true", "return time.Duration(s) * time.Second, true", "TestParseRetryAfter"),
 ("gate map unbounded", "service_retry.go", "if _, known := g.until[host]; !known && len(g.until) >= maxGateHosts {\n\t\tif u.After", "if false {\n\t\tif u.After", "TestRetryGateBoundsItsMap"),
 ("breaker needs 6 failures", "service_breaker.go", "breakerFailures = 5", "breakerFailures = 6", "TestBreakerOpensOnFifthFailureInWindow"),
 ("breaker window boundary inclusive", "service_breaker.go", "now.Sub(f) < breakerWindow", "now.Sub(f) <= breakerWindow", "TestBreakerWindowBoundarySecond"),
 ("breaker window never expires", "service_breaker.go", "now.Sub(f) < breakerWindow", "true", "TestBreakerWindowBoundarySecond"),
 ("breaker cooldown boundary inclusive", "service_breaker.go", "b.clk.Now().Sub(b.openedAt) < breakerCooldown", "b.clk.Now().Sub(b.openedAt) <= breakerCooldown", "TestBreakerCooldownAndProbe"),
 ("breaker lets every probe through", "service_breaker.go", "case halfOpen:\n\t\treturn ticket{}, ErrBreakerOpen", "case halfOpen:\n\t\treturn ticket{gen: b.gen}, nil", "TestBreakerCooldownAndProbe"),
 ("success resets the window", "service_breaker.go", "if ok {\n\t\t\treturn\n\t\t}\n\t\tkeep", "if ok {\n\t\t\tb.fails = nil\n\t\t\treturn\n\t\t}\n\t\tkeep", "TestBreakerSuccessDoesNotResetWindow"),
 ("4xx counts as failure", "service_client.go", "resp.StatusCode < http.StatusInternalServerError", "resp.StatusCode < http.StatusBadRequest", "TestClientBreakerCountsServerFailuresOnly"),
 ("breaker never consulted", "service_client.go", "tk, err := c.br.allow()\n\tif err != nil {", "tk, _ := c.br.allow()\n\tif err := error(nil); err != nil {", "TestClientBreakerCountsServerFailuresOnly"),
 ("blocked redirect counts as failure", "service_failed.go", "c.br.skip(tk)\n\t\treturn err", "c.br.record(tk, false)\n\t\treturn err", "TestBlockedRedirectDoesNotCountAsFailure"),
 ("explicit Accept-Encoding kept", "service_failed.go", "r.Header.Set(\"Accept-Encoding\", \"identity\")", "", "TestR3RequestsAlwaysAskForIdentity"),
 ("unsolicited Content-Encoding delivered", "service_client.go", "if encoded(resp.Header) {", "if false {", "TestUnsolicitedContentEncodingIsRefused"),
 ("stale completion resolves the breaker", "service_breaker.go", "if t.gen != b.gen {\n\t\treturn\n\t}", "", "TestReviewStaleCompletionDoesNotCloseHalfOpen"),
 ("stale skip releases the probe slot", "service_breaker.go", "if t.probe && t.gen == b.gen && b.state == halfOpen {", "if b.state == halfOpen {", "TestStaleFailureAndSkipDoNotMoveHalfOpen"),
 ("resolver error text returned", "service_dialer.go", "return nil, transport(\"dns\")", "return nil, err", "TestDialerErrorsAreSanitisedAtTheSource"),
 ("dial error text returned", "service_dialer.go", "transport(failReason(last))", "last", "TestDialerErrorsAreSanitisedAtTheSource"),
 ("transport errors passed through", "service_failed.go", "return transport(failReason(err))", "return err", "TestUpstreamAbortIsSanitised"),
 ("TLS failures not classified at the handshake", "service_tls.go", "if err := tc.HandshakeContext(ctx); err != nil {", "if err := tc.HandshakeContext(ctx); err != nil && false {", "TestReviewTLSVersionErrorTyped"),
 ("redirect Retry-After not enforced", "service_redirect.go", "if c.rg.check(host) != nil {", "if false {", "TestReviewRetryAfterOnRedirect"),
 ("redirect Retry-After not noted", "service_retry.go", "http.StatusMovedPermanently, http.StatusFound,", "http.StatusMovedPermanently,", "TestReviewRetryAfterOnRedirect"),
 ("HEAD declared length counted", "service_failed.go", "method != http.MethodHead && ", "", "TestReviewHeadRepresentationLengthNotBody"),
 ("huge Retry-After ignored", "service_retry.go", "return MaxRetryAfter, true // any", "return 0, false // any", "TestReviewHugeRetryAfterIsCapped"),
 ("redirect with Retry-After is followed or replayed", "service_redirect.go", "return http.ErrUseLastResponse", "return nil", "TestR2PersistentRedirectRetryAfterIsResumable"),
 ("only the first Content-Encoding field read", "service_failed.go", "h.Values(\"Content-Encoding\")", "[]string{h.Get(\"Content-Encoding\")}", "TestR2MultipleEncodingHeaders"),
 ("only the first coding of a list read", "service_failed.go", "strings.Split(v, \",\")", "strings.Split(v, \",\")[:1]", "TestR2MultipleEncodingHeaders"),
 ("body read errors passed through", "service_body.go", "err = bodyError(err)\n\t\tl.err = err", "l.err = err", "TestR2ReadErrorRedaction"),
 ("body close errors passed through", "service_body.go", "return bodyError(err)\n\t}\n\treturn nil", "return err\n\t}\n\treturn nil", "TestLimitedCloseErrorIsSanitised"),
 ("transport decompression on", "service_client.go", "DisableCompression: true", "DisableCompression: false", "TestR3RequestsAlwaysAskForIdentity"),
 ("a live gate is evicted for another host", "service_retry.go", "if u.After(g.overflow) {\n\t\t\tg.overflow = u\n\t\t}\n\t\treturn", "for h := range g.until {\n\t\t\tdelete(g.until, h)\n\t\t\tbreak\n\t\t}", "TestR3GateNeverEvictsALiveGate"),
 ("overflow gate ignored", "service_retry.go", "&& now.Before(g.overflow)", "&& false", "TestR3GateNeverEvictsALiveGate"),
 ("HTTP/2 path decodes", "service_failed.go", "return true\n\t\t\t}\n\t\t}\n\t}\n\treturn false", "return false\n\t\t\t}\n\t\t}\n\t}\n\treturn false", "TestR3HTTP2RepeatedGzipFieldsRefused"),
]
killed, bad = 0, []
for name, f, old, new, test in M:
    path = f"{P}/{f}"
    shutil.copy(path, path + ".orig")
    try:
        s = open(path).read()
        if old not in s:
            print(f"BROKEN   {name}: pattern not found in {f}"); bad.append(name); continue
        open(path, "w").write(s.replace(old, new, 1))
        r = subprocess.run(["go", "test", "-count=1", "-timeout", "60s", "-run", f"^{test}$", "./" + P + "/"], capture_output=True, text=True)
        out = r.stdout + r.stderr
        if "[build failed]" in out or "panic:" in out:
            print(f"BROKEN   {name}: build failure or panic"); bad.append(name)
        elif r.returncode != 0 and f"--- FAIL: {test} " in out:
            killed += 1; print(f"KILLED   {name}  ({test})")
        else:
            print(f"SURVIVED {name}  ({test})"); bad.append(name)
    finally:
        shutil.move(path + ".orig", path)
print(f"mutations: {len(M)}, killed: {killed}, survived or broken: {len(bad)}")
for b in bad: print("  -", b)
sys.exit(1 if bad else 0)
PY
rc=$?
rm -rf "$W"
exit $rc
