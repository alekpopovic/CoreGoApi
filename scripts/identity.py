"""Bootstrap a disposable OAuth server and a second realm acting as a SAML IdP."""
import http.client
import json
import os
from pathlib import Path
import secrets
import time
import urllib.parse

BASE = "http://id.localhost:8180"
BROKER = BASE + "/realms/corego"
ACS = BROKER + "/broker/enterprise/endpoint"
SSO = BASE + "/realms/enterprise/protocol/saml"
headers = {"Host": "id.localhost:8180"}


def request(method, path, body=None, accept=(200, 201, 204)):
    connection = http.client.HTTPConnection("127.0.0.1", 8180, timeout=5)
    try:
        form = isinstance(body, str)
        mime = "application/x-www-form-urlencoded" if form else "application/json"
        connection.request(method, path, body if form or body is None else json.dumps(body),
                           {**headers, "Content-Type": mime})
        response = connection.getresponse()
        data = response.read()
        if response.status not in accept:
            raise RuntimeError(f"{method} {path} failed with HTTP {response.status}")
        return json.loads(data) if data else None
    finally:
        connection.close()


def create(path, body):
    request("POST", "/admin/realms" + path, body, (201, 204, 409))


def bootstrap():
    for _ in range(90):
        try:
            request("GET", "/realms/master/.well-known/openid-configuration")
            break
        except (OSError, http.client.HTTPException, RuntimeError):
            time.sleep(1)
    else:
        raise RuntimeError("Local identity server did not start")
    login = urllib.parse.urlencode(dict(grant_type="password", client_id="admin-cli",
                                       username="local-bootstrap", password=os.environ["COREGO_LOCAL_BOOTSTRAP"]))
    auth = request("POST", "/realms/master/protocol/openid-connect/token", login)
    headers["Authorization"] = "Bearer " + auth["access_token"]
    password = Path("tmp/identity/password")
    if not password.exists():
        with password.open("x") as fp:
            fp.write(secrets.token_urlsafe(24))
    for realm in ("corego", "enterprise"):
        create("", dict(realm=realm, enabled=True, sslRequired="none", registrationAllowed=False,
                        bruteForceProtected=True))
        create(f"/{realm}/users", dict(username=realm, email=realm+"@example.org", enabled=True,
                                      emailVerified=True, firstName="Local", lastName="Demo",
                                      credentials=[dict(type="password", value=password.read_text(), temporary=False)]))
    create("/corego/clients", dict(clientId="corego-api", publicClient=True, protocol="openid-connect",
                                  redirectUris=["http://localhost:4000/auth/callback"],
                                  standardFlowEnabled=True, directAccessGrantsEnabled=False, implicitFlowEnabled=False,
                                  attributes={"pkce.code.challenge.method": "S256"}))
    create("/enterprise/clients", dict(clientId=BROKER, protocol="saml", redirectUris=[ACS],
        attributes={"saml.client.signature": "false", "saml.server.signature": "true",
                    "saml.assertion.signature": "true", "saml.force.post.binding": "true",
                    "saml_assertion_consumer_url_post": ACS, "saml_name_id_format": "email",
                    "saml.signature.algorithm": "RSA_SHA256"}))
    keys = request("GET", "/admin/realms/enterprise/keys")
    cert = next(k["certificate"] for k in keys["keys"] if k["kid"] == keys["active"]["RS256"])
    create("/corego/identity-provider/instances", dict(alias="enterprise", providerId="saml", enabled=True,
        config=dict(singleSignOnServiceUrl=SSO, entityId=BROKER, idpEntityId=BASE+"/realms/enterprise",
                    nameIDPolicyFormat="urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
                    validateSignature="true", signingCertificate=cert, postBindingResponse="true",
                    wantAssertionsSigned="true", wantAuthnRequestsSigned="false")))
    print("Local OAuth and SAML realms ready")


if __name__ == "__main__":
    bootstrap()
