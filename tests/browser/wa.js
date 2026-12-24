const { chromium } = require("playwright-core");
(async () => {
  const b = await chromium.launch();
  try {
    const p = await b.newPage(),
      cdp = await p.context().newCDPSession(p);
    await cdp.send("WebAuthn.enable");
    await cdp.send("WebAuthn.addVirtualAuthenticator", {
      options: {
        protocol: "ctap2",
        transport: "internal",
        hasResidentKey: true,
        hasUserVerification: true,
        isUserVerified: true,
        automaticPresenceSimulation: true,
      },
    });
    await p.goto(process.env.TEST_URL + "/admin");
    await p.evaluate(async ({token,password}) => {
      const call = async (path, method, body, access) => {
        const r = await fetch(path, {
          method,
          headers: {
            "Content-Type": "application/json",
            ...(access ? { Authorization: "Bearer " + access } : {}),
          },
          body: body && JSON.stringify(body),
        });
        if (!r.ok) throw Error(method + " " + path + " " + r.status);
        return r.json();
      };
      const reg = "/v1/me/passkeys",
        login = "/v1/tokens/passkey";
      const start = await call(
        reg,
        "POST",
        { password },
        token,
      );
      const cred = await navigator.credentials.create({
        publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(
          start.options.publicKey,
        ),
      });
      await call(
        reg,
        "PUT",
        { ceremony: start.ceremony, credential: cred },
        token,
      );
      const challenge = await call(login, "POST", {});
      const signed = await navigator.credentials.get({
        publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(
          challenge.options.publicKey,
        ),
      });
      const session = await call(login, "PUT", {
        ceremony: challenge.ceremony,
        credential: signed,
      });
      if (!session.authentication_token) throw Error("missing session");
    }, {token:process.env.FIXTURE,password:process.env.PASSKEY_TEST_PASSWORD||"example-password"});
    console.log("WebAuthn passed");
  } finally {
    await b.close();
  }
})().catch((e) => {
  console.error(e.message.slice(0, 150));
  process.exit(1);
});
