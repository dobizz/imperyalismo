#!/usr/bin/env python3
"""Logs real MCP clients in to a protected MCP endpoint, for decision 0002. Throwaway code.

    python3 docs/decisions/0002-prototype/run.py [--clients inspector,claude,codex] [--features cimd,resource-indicators]

It starts its own Keycloak on a free port and removes it at the end. It never touches the one of `make up`.
Needs Docker, Go, Node.js and internet access. Clients keep their files in a temporary home.
"""

import argparse
import base64
import fcntl
import hashlib
import html.parser
import json
import os
import pathlib
import pty
import re
import secrets
import select
import shutil
import signal
import socket
import struct
import subprocess
import sys
import tempfile
import termios
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[2]
CONTAINER = f"imperyalismo-p12-01-keycloak-{os.getpid()}"
IMAGE = re.search(r"image: (quay\.io/keycloak/\S+)", (ROOT / "docker-compose.yaml").read_text())[1]
INSPECTOR = "@modelcontextprotocol/inspector@2.21.0"
SCOPES = ["game:read", "game:economy", "game:military", "game:diplomacy", "game:chat"]
# The pre-registered client for agents that have no metadata document. A loopback address without a port accepts every port.
AGENT = "imperyalismo-agent"
CALLBACKS = ["http://127.0.0.1/oauth/callback", "http://127.0.0.1/callback", "http://localhost/callback"]
# Hosts whose client metadata documents are accepted, and the others that an address inside those documents may name.
TRUSTED = ["claude.ai", "chatgpt.com"]
NAMED = ["localhost", "127.0.0.1", "persistent.oaistatic.com"]

failures = []


def say(text):
    print(re.sub(r"eyJ[\w-]+\.[\w.-]+", "[token]", re.sub(r"([?&](?:code|state|code_challenge|session_state)=)[^&\s]+", r"\1[redacted]", text)), flush=True)


def check(what, ok, detail=""):
    say(f"{'PASS' if ok else 'FAIL'}  {what}{'  ' + str(detail) if detail else ''}")
    if not ok:
        failures.append(what)


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Stay(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *_):
        return None


def request(method, url, form=None, body=None, headers=None, cookies=None):
    """Returns status, headers and text, also for errors and redirects. It reads and changes the cookies."""
    data = urllib.parse.urlencode(form).encode() if form is not None else json.dumps(body).encode() if body is not None else None
    headers = dict(headers or {})
    if body is not None:
        headers["Content-Type"] = "application/json"
    if cookies:
        headers["Cookie"] = "; ".join(f"{k}={v}" for k, v in cookies.items())
    req = urllib.request.Request(url, data, headers, method=method)
    try:
        res = urllib.request.build_opener(Stay).open(req, timeout=30)
    except urllib.error.HTTPError as error:
        res = error
    with res:
        # By hand, because Python's cookie jar keeps Secure cookies from http://localhost, unlike browsers.
        for cookie in res.headers.get_all("Set-Cookie") or [] if cookies is not None else []:
            name, _, value = cookie.partition(";")[0].partition("=")
            cookies[name] = value
        return res.status, res.headers, res.read().decode(errors="replace")


class Form(html.parser.HTMLParser):
    def __init__(self, page):
        super().__init__()
        self.action, self.fields, self.text, self.skip = None, {}, [], False
        self.feed(page)

    def handle_starttag(self, tag, attrs):
        attrs, self.skip = dict(attrs), tag in ("script", "style", "title")
        if tag == "form" and self.action is None:
            self.action = attrs.get("action")
        if tag == "input" and attrs.get("name"):
            self.fields[attrs["name"]] = attrs.get("value") or ""

    def handle_endtag(self, _):
        self.skip = False

    def handle_data(self, data):
        if data.strip() and not self.skip:
            self.text.append(data.strip())


def browse(authorize_url, issuer):
    """Signs alice in at Keycloak's pages, as a person would, and returns where Keycloak sends the browser."""
    cookies = {}
    status, headers, page = request("GET", authorize_url, cookies=cookies)
    for _ in range(6):
        if status in (302, 303):
            target = urllib.parse.urljoin(authorize_url, headers["Location"])
            if not target.startswith(issuer):
                return target
            status, headers, page = request("GET", target, cookies=cookies)
            continue
        form = Form(page)
        if status != 200 or not form.action:
            raise RuntimeError(f"Keycloak answered {status}: {' '.join(form.text)[-300:]}")
        action = urllib.parse.urljoin(authorize_url, form.action)
        if "username" in form.fields:
            say("      browser: login page, signs in as alice")
            fields = {"username": "alice", "password": "password"}
        else:
            say(f"      browser: consent page says: {' | '.join(form.text)}")
            fields = {k: v for k, v in form.fields.items() if k != "cancel"}
        status, headers, page = request("POST", action, form=fields, cookies=cookies)
    raise RuntimeError("the login did not end")


def login(issuer, client, scope, resource=None, pkce=True):
    """A plain login without an MCP client, for the tokens that the endpoint must refuse and for the refresh tests."""
    verifier, redirect = secrets.token_urlsafe(48), "http://127.0.0.1:9/callback"
    query = {"response_type": "code", "client_id": client, "redirect_uri": redirect, "scope": scope, "state": "x"}
    if pkce:
        digest = hashlib.sha256(verifier.encode()).digest()
        query |= {"code_challenge_method": "S256", "code_challenge": base64.urlsafe_b64encode(digest).rstrip(b"=").decode()}
    if resource:
        query["resource"] = resource
    back = browse(f"{issuer}/protocol/openid-connect/auth?{urllib.parse.urlencode(query)}", issuer)
    answer = dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(back).query))
    if "code" not in answer:
        return answer
    form = {"grant_type": "authorization_code", "code": answer["code"], "client_id": client, "redirect_uri": redirect}
    form |= {"code_verifier": verifier} if pkce else {}
    form |= {"resource": resource} if resource else {}
    return token(issuer, form)


def token(issuer, form):
    return json.loads(request("POST", f"{issuer}/protocol/openid-connect/token", form=form)[2])


def claims(raw):
    part = raw.split(".")[1]
    return json.loads(base64.urlsafe_b64decode(part + "=" * (-len(part) % 4)))


def start_keycloak(temp, port, features):
    realm = temp / "realm-imperyalismo.json"
    realm.write_text((ROOT / "deploy/keycloak/realm-imperyalismo.json").read_text())
    subprocess.run(["docker", "run", "--detach", "--rm", "--name", CONTAINER, "--label", f"IMPERYALISMO_TEST_RUN={os.environ['IMPERYALISMO_TEST_RUN']}", "--publish", f"127.0.0.1:{port}:8080",
                    "--env", "KC_BOOTSTRAP_ADMIN_USERNAME=admin", "--env", "KC_BOOTSTRAP_ADMIN_PASSWORD=admin",
                    "--env", f"KC_HOSTNAME=http://localhost:{port}",
                    "--volume", f"{realm}:/opt/keycloak/data/import/realm-imperyalismo.json:ro",
                    IMAGE, "start-dev", "--import-realm", *([f"--features={features}"] if features else [])], check=True, stdout=subprocess.DEVNULL)
    issuer = f"http://localhost:{port}/realms/imperyalismo"
    for _ in range(120):
        try:
            if request("GET", issuer)[0] == 200:
                return issuer
        except OSError:
            pass
        time.sleep(1)
    raise RuntimeError("Keycloak did not start")


def configure(port, resource, features):
    """The changes to the realm that P12-02 needs, through the admin API, because an existing realm is not imported again."""
    base = f"http://localhost:{port}"
    admin = json.loads(request("POST", f"{base}/realms/master/protocol/openid-connect/token", form={
        "grant_type": "password", "client_id": "admin-cli", "username": "admin", "password": "admin"})[2])["access_token"]

    def call(method, path, body=None):
        status, _, text = request(method, f"{base}/admin/realms/imperyalismo{path}", body=body, headers={"Authorization": f"Bearer {admin}"})
        if status >= 300:
            raise RuntimeError(f"{method} {path} answered {status}: {text}")
        return json.loads(text) if text else None

    # Refresh tokens rotate, and one that is used twice ends the login.
    call("PUT", "", {"revokeRefreshToken": True, "refreshTokenMaxReuse": 0, "accessTokenLifespan": 300})
    audience = {"name": "audience of /mcp", "protocol": "openid-connect", "protocolMapper": "oidc-audience-mapper",
                "config": {"included.custom.audience": resource, "access.token.claim": "true", "id.token.claim": "false"}}
    for scope in SCOPES:
        call("POST", "/client-scopes", {
            "name": scope, "protocol": "openid-connect", "protocolMappers": [audience],
            "attributes": {"include.in.token.scope": "true", "display.on.consent.screen": "true", "consent.screen.text": f"Play for you: {scope}"}})
    for scope in call("GET", "/client-scopes"):
        if scope["name"] in SCOPES:
            call("PUT", f"/default-optional-client-scopes/{scope['id']}")
        if scope["name"] in ("profile", "email", "roles", "web-origins", "acr"):
            # So that the token of an agent does not carry the player's name and email address. Clients that exist keep theirs.
            call("DELETE", f"/default-default-client-scopes/{scope['id']}")
    public = {"enabled": True, "publicClient": True, "standardFlowEnabled": True, "directAccessGrantsEnabled": False,
              "fullScopeAllowed": False, "redirectUris": CALLBACKS, "attributes": {"pkce.code.challenge.method": "S256"}}
    call("POST", "/clients", public | {"clientId": AGENT, "name": "Your AI agent", "consentRequired": True})
    call("POST", "/clients", public | {"clientId": "short-lived", "attributes": {"access.token.lifespan": "1"}})
    other = audience | {"name": "another audience", "config": audience["config"] | {"included.custom.audience": "https://elsewhere.example/api"}}
    call("POST", "/clients", public | {"clientId": "other-app", "protocolMappers": [other]})
    profiles = [{"name": "public-clients-use-pkce", "executors": [{"executor": "pkce-enforcer", "configuration": {"auto-configure": True}}]}]
    policies = [{"name": "public-clients-use-pkce", "enabled": True, "profiles": ["public-clients-use-pkce"], "conditions": [
        {"condition": "client-access-type", "configuration": {"type": ["public"]}}]}]
    if "cimd" in features:
        profiles.append({"name": "agent-documents", "executors": [{"executor": "client-id-metadata-document", "configuration": {
            "cimd-allow-http-scheme": False, "cimd-restrict-same-domain": False,
            "cimd-allow-permitted-domains": TRUSTED + NAMED,
            "accept-public-client-with-confidential-client-only-grant": True,
            "cimd-resource-indicator-allow-list": [resource] if "resource-indicators" in features else []}}]})
        policies.append({"name": "agent-documents", "enabled": True, "profiles": ["agent-documents"], "conditions": [
            {"condition": "client-id-uri", "configuration": {
                "client-id-uri-scheme": ["https"], "client-id-uri-allow-permitted-domains": TRUSTED}}]})
    call("PUT", "/client-policies/profiles", {"profiles": profiles})
    call("PUT", "/client-policies/policies", {"policies": policies})


def in_terminal(command, env, issuer, paste):
    """Runs a client in a terminal of its own and follows the login address that it prints."""
    say(f"      $ {' '.join(command)}")
    pid, terminal = pty.fork()
    if pid == 0:
        os.chdir(env["HOME"])
        os.execvpe(command[0], command, env)
    fcntl.ioctl(terminal, termios.TIOCSWINSZ, struct.pack("HHHH", 50, 4000, 0, 0))
    output, followed, deadline = "", False, time.time() + 60
    while time.time() < deadline:
        if select.select([terminal], [], [], 1)[0]:
            try:
                data = os.read(terminal, 65536)
            except OSError:
                break
            if not data:
                break
            output += data.decode(errors="replace")
        found = re.search(re.escape(issuer) + r"/protocol/openid-connect/auth\?[^\s\x07\x1b\"]+(?=[\s\x07\x1b\"])", output)
        if found and not followed:
            followed = True
            # Beside this loop, because the client stops when nobody reads what it prints.
            threading.Thread(target=follow, args=(found[0], issuer, terminal if paste else None), daemon=True).start()
    else:
        say("      stopped after 60 seconds")
    try:
        time.sleep(0.5)  # It closed the terminal, so it is about to end by itself.
        os.killpg(pid, signal.SIGKILL)
    except (ProcessLookupError, PermissionError):
        pass
    code = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
    os.close(terminal)
    plain = re.sub(r"\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-9;?]*[ -/]*[@-~]", "", output).replace("\r", "")
    for line in plain.splitlines():
        if line.strip():
            say("      | " + line.rstrip()[:1500])
    return code, plain


def follow(url, issuer, terminal):
    """Is the person: opens the address, signs in, and lets the browser return, or pastes where it was sent."""
    show_authorize(url)
    try:
        back = browse(url, issuer)
        say(f"      browser: back to {back}")
        if terminal is None:
            request("GET", back)
        else:
            time.sleep(1)
            os.write(terminal, back.encode() + b"\r")
    except (OSError, RuntimeError) as error:
        say(f"      browser: {error}")


def show_authorize(url):
    query = dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(url).query))
    keep = ["client_id", "redirect_uri", "scope", "resource", "code_challenge_method"]
    say("      client asks for: " + json.dumps({k: query.get(k) for k in keep}))


def environment(home):
    env = {k: os.environ[k] for k in ("PATH", "LANG", "TMPDIR") if k in os.environ}
    return env | {"HOME": str(home), "TERM": "xterm-256color", "MCP_AUTO_OPEN_ENABLED": "false", "MCP_STORAGE_DIR": str(home / "inspector"),
                  "npm_config_cache": str(home / "npm"), "CLAUDE_CONFIG_DIR": str(home / "claude"), "CODEX_HOME": str(home / "codex")}


def inspector(home, issuer, resource):
    code, output = in_terminal(["npx", "--yes", INSPECTOR, "--cli", "--server-url", resource, "--transport", "http",
                                "--callback-url", f"http://127.0.0.1:{free_port()}/oauth/callback", "--client-id", AGENT, "--protocol-era", "modern", "--oauth-debug",
                                "--method", "tools/call", "--tool-name", "whoami"], environment(home), issuer, paste=False)
    check("MCP Inspector logs in and calls the tool", code == 0 and "00000000-0000-4000-8000-000000000001" in output, f"exit {code}")


def claude(home, issuer, resource):
    env = environment(home)
    (home / "claude").mkdir()
    # On macOS a home without a keychain loses the login. This stands in for the keychain tool, so that Claude Code uses a file.
    (home / "bin").mkdir()
    (home / "bin/security").write_text("#!/bin/sh\nexit 44\n")
    (home / "bin/security").chmod(0o755)
    env["PATH"] = f"{home / 'bin'}:{env['PATH']}"
    say(subprocess.run(["claude", "--version"], env=env, capture_output=True, text=True).stdout.strip())
    subprocess.run(["claude", "mcp", "add", "--scope", "user", "--transport", "http", "game", resource], env=env, cwd=home, check=True, stdout=subprocess.DEVNULL)
    code, output = in_terminal(["claude", "mcp", "login", "game", "--no-browser"], env, issuer, paste=False)
    listed = subprocess.run(["claude", "mcp", "list"], env=env, cwd=home, capture_output=True, text=True, timeout=60).stdout
    say("      | " + listed.strip().replace("\n", "\n      | "))
    check("Claude Code logs in with its metadata document and connects", code == 0 and "Connected" in listed, f"exit {code}")


def codex(home, issuer, resource):
    env = environment(home)
    (home / "codex").mkdir()
    (home / "codex/config.toml").write_text(f'mcp_oauth_credentials_store = "file"\n[mcp_servers.game]\nurl = "{resource}"\n')
    say(subprocess.run(["codex", "--version"], env=env, capture_output=True, text=True).stdout.strip())
    code, _ = in_terminal(["codex", "mcp", "login", "game", "--no-browser"], env, issuer, paste=True)
    check("Codex logs in with its metadata document", code == 0, f"exit {code}")


def refusals(issuer, resource):
    def call(raw):
        headers = {"Accept": "application/json, text/event-stream", "Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/list"}
        headers |= {"Authorization": f"Bearer {raw}"} if raw else {}
        meta = {"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": {}}
        status, got, _ = request("POST", resource, body={"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {"_meta": meta}}, headers=headers)
        return status, got["WWW-Authenticate"]

    status, challenge = call(None)
    check("no token is refused", status == 401 and "resource_metadata=" in challenge, f"{status} {challenge}")
    good = login(issuer, AGENT, "openid game:read", resource)
    say("      claims: " + json.dumps({k: claims(good["access_token"]).get(k) for k in ("iss", "aud", "azp", "sub", "typ", "scope")}))
    check("a token for /mcp is accepted", call(good["access_token"])[0] == 200)
    say(f"      it lasts {good['expires_in']} seconds, the refresh token {good['refresh_expires_in']}")
    say(f"      all claims of the access token: {sorted(claims(good['access_token']))}")
    other = login(issuer, "other-app", "openid")["access_token"]
    status, challenge = call(other)
    check("a token of the same issuer and player for another audience is refused", status == 401, f"aud {claims(other)['aud']}: {status} {challenge}")
    check("a token without an audience is refused", call(login(issuer, AGENT, "openid")["access_token"])[0] == 401)
    check("an ID token is refused", call(good["id_token"])[0] == 401)
    head, body, signature = good["access_token"].split(".")
    check("a changed token is refused", call(f"{head}.{body}.{signature[::-1]}")[0] == 401)
    check("a token without game:read is refused with 403", call(login(issuer, AGENT, "openid game:chat", resource)["access_token"])[0] == 403)
    short = login(issuer, "short-lived", "openid game:read", None)["access_token"]
    time.sleep(3)
    check("an expired token is refused", call(short)[0] == 401)

    old = good["refresh_token"]
    form = {"grant_type": "refresh_token", "client_id": AGENT}
    fresh = token(issuer, form | {"refresh_token": old})
    check("a refresh gives a token for /mcp", call(fresh["access_token"])[0] == 200, claims(fresh["access_token"])["aud"])
    again = token(issuer, form | {"refresh_token": old})
    check("a refresh token works once", "error" in again, again.get("error_description"))
    offline = login(issuer, AGENT, "openid game:read offline_access", resource)
    fresh = token(issuer, form | {"refresh_token": offline["refresh_token"]})
    say(f"      offline: aud {claims(offline['access_token'])['aud']}, after a refresh {claims(fresh['access_token'])['aud']}, the refresh token lasts {fresh['refresh_expires_in']}")
    elsewhere = login(issuer, AGENT, "openid game:read", "https://elsewhere.example/mcp")
    say(f"      asked for the resource https://elsewhere.example/mcp: {claims(elsewhere['access_token'])['aud'] if 'access_token' in elsewhere else elsewhere}")

    answer = login(issuer, AGENT, "openid game:read", resource, pkce=False)
    check("the pre-registered client cannot leave out PKCE", "error" in answer, answer.get("error_description"))
    status, _, text = request("POST", f"{issuer}/clients-registrations/openid-connect", body={"client_name": "stranger", "redirect_uris": CALLBACKS})
    check("dynamic registration by strangers is refused", status in (401, 403), f"{status} {text}")


def documents(issuer, resource):
    """What Keycloak does with client metadata documents, asked with the address of a real one."""
    client = "https://claude.ai/oauth/claude-code-client-metadata"
    query = {"response_type": "code", "client_id": client, "redirect_uri": "http://localhost:9/callback", "scope": "game:read", "resource": resource}

    def ask(**changes):
        return request("GET", f"{issuer}/protocol/openid-connect/auth?{urllib.parse.urlencode(query | changes)}")

    status, headers, _ = ask()
    check("a client with a document cannot leave out PKCE", "error=invalid_request" in (headers["Location"] or ""), f"{status} {headers['Location']}")
    status, _, page = ask(client_id="https://stranger.example/client.json")
    check("a document from an unknown host is refused", status == 400, f"{status} {' '.join(Form(page).text)[-60:]}")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--clients", default="inspector", help="inspector, claude and codex, with commas. The last two must be installed")
    parser.add_argument("--features", default="cimd", help="experimental features of Keycloak, or an empty text for none")
    options = parser.parse_args()
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    temp = pathlib.Path(tempfile.mkdtemp(prefix="p12-01-")).resolve()
    endpoint = None
    try:
        subprocess.run(["go", "build", "-o", temp / "endpoint", "."], cwd=HERE, check=True)
        port, resource = free_port(), f"http://localhost:{free_port()}/mcp"
        features = options.features
        say(f"== {IMAGE} with {'the features ' + features if features else 'no experimental features'}, {time.strftime('%Y-%m-%d')}")
        issuer = start_keycloak(temp, port, features)
        configure(port, resource, features)
        endpoint_log = open(temp / "endpoint.log", "w")
        endpoint = subprocess.Popen([temp / "endpoint"], env=os.environ | {"ISSUER": issuer, "RESOURCE": resource}, stderr=endpoint_log)
        for _ in range(50):
            try:
                request("GET", resource)
                break
            except OSError:
                time.sleep(0.1)
        settings = json.loads(request("GET", issuer.replace("/realms/", "/.well-known/oauth-authorization-server/realms/"))[2])
        names = ("issuer", "code_challenge_methods_supported", "authorization_response_iss_parameter_supported",
                 "client_id_metadata_document_supported", "token_endpoint_auth_methods_supported")
        say("      authorization server metadata: " + json.dumps({k: settings.get(k) for k in names}))
        for name in options.clients.split(","):
            say(f"== {name}")
            home = temp / name
            home.mkdir()
            offset = (temp / "endpoint.log").stat().st_size
            {"inspector": inspector, "claude": claude, "codex": codex}[name](home, issuer, resource)
            say("      endpoint saw:\n      > " + (temp / "endpoint.log").read_text()[offset:].strip().replace("\n", "\n      > "))
        say("== tokens")
        refusals(issuer, resource)
        if "cimd" in features:
            say("== client metadata documents")
            documents(issuer, resource)
    finally:
        if endpoint:
            endpoint.terminate()
            endpoint.wait()
        subprocess.run(["docker", "stop", CONTAINER], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        shutil.rmtree(temp, ignore_errors=True)
    say(f"== {'FAILED: ' + '; '.join(failures) if failures else 'all checks passed'}")
    return bool(failures)


if __name__ == "__main__":
    if "IMPERYALISMO_TEST_RUN" not in os.environ:  # Starts again with a guard, which cleans up even after kill -9. See tests/README.md.
        subprocess.run(["make", "-C", ROOT, "testrun"], check=True)
        guarded = [str(ROOT / "server/bin/testrun"), "run", "-without=databases", sys.executable, *sys.argv]
        os.execv(guarded[0], guarded)
    sys.exit(main())
