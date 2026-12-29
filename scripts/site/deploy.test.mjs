import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { deploy } from "./deploy.mjs";

// The test runner runs each file in its own process. Never contact a real service.
const previous = "00000000-0000-0000-0000-000000000001";
process.env.PREVIOUS_VERSION = previous;
process.env.CLOUDFLARE_ACCOUNT_ID = "a".repeat(32);
process.env.CLOUDFLARE_API_TOKEN = "fake-deploy";
const result = value => Response.json({ success: true, result: value });

test("dry run makes no requests", async t => {
  t.mock.method(globalThis, "fetch", () => assert.fail("network in dry run"));
  await deploy("preview");
});

for (const scenario of ["upload", "unchanged", "unknown asset", "concurrent deployment"]) {
  test(scenario, async t => {
    let uploads = 0, writes = 0, reads = 0;
    t.mock.method(globalThis, "fetch", async (url, options) => {
      const path = new URL(url).pathname;
      assert.equal(options.redirect, "error");
      if (url.startsWith("https://afterf12.en3rypt.com/")) {
        assert.equal(options.headers, undefined);
        return new Response(await readFile(new URL("../../site/index.html", import.meta.url)));
      }
      assert.equal(new URL(url).origin, "https://api.cloudflare.com");
      if (path.endsWith("/assets/upload")) {
        uploads++;
        assert.equal(options.headers.Authorization, "Bearer fake-upload");
        assert.equal([...options.body.keys()].length, 1);
        return result({ jwt: "complete" });
      }
      assert.equal(options.headers.Authorization, "Bearer fake-deploy");
      if (path.endsWith("/settings")) return result({ bindings: [], compatibility_date: "2026-01-01" });
      if (path.endsWith("/deployments")) {
        const moved = ++reads > 1 && scenario === "concurrent deployment";
        const version_id = moved ? previous.replace(/1$/, "2") : previous;
        return result({ deployments: [{ versions: [{ version_id, percentage: 100 }] }] });
      }
      if (path.endsWith("/assets-upload-session")) {
        const { manifest } = JSON.parse(options.body);
        assert.ok(manifest["/index.html"]);
        if (scenario === "unchanged") return result({ jwt: "complete", buckets: [] });
        const hash = scenario === "unknown asset" ? "oops" : manifest["/index.html"].hash;
        return result({ jwt: "fake-upload", buckets: [[hash]] });
      }
      assert.ok(path.endsWith("/scripts/afterf12-site"));
      assert.equal(options.method, "PUT");
      const metadata = JSON.parse(await options.body.get("metadata").text());
      assert.equal(metadata.assets.jwt, "complete");
      writes++;
      return result({});
    });
    if (scenario === "unknown asset" || scenario === "concurrent deployment") {
      await assert.rejects(deploy("publish"), /unknown asset|Concurrent deployment/);
      assert.equal(writes, 0);
    } else {
      await deploy("publish");
      assert.equal(writes, 1);
      assert.equal(uploads, scenario === "unchanged" ? 0 : 1);
    }
  });
}
