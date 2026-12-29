// Deploy only the checked static inventory. No package install or Worker code.
import { createHash } from "node:crypto";
import { appendFile, readFile } from "node:fs/promises";
import { extname } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const types = {
  ".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png",
};
const files = JSON.parse(await readFile(new URL("files.json", import.meta.url)));
const assets = new Map();
const manifest = {};
for (const name of files) {
  const ext = extname(name);
  if (!/^(?:[a-z0-9_-]+\/)*[a-z0-9_-]+\.[a-z]+$/.test(name) || !types[ext]) {
    throw Error("Invalid static asset name");
  }
  const bytes = await readFile(new URL(`../../site/${name}`, import.meta.url));
  const data = bytes.toString("base64");
  const hash = createHash("sha256").update(data + ext.slice(1)).digest("hex").slice(0, 32);
  manifest[`/${name}`] = { hash, size: bytes.length };
  assets.set(hash, new Blob([data], { type: types[ext] }));
}
const worker = "/scripts/afterf12-site";
async function api(path, method = "GET", body, authorization = process.env.CLOUDFLARE_API_TOKEN) {
  const account = process.env.CLOUDFLARE_ACCOUNT_ID;
  const headers = { Authorization: `Bearer ${authorization}` };
  if (typeof body === "string") headers["Content-Type"] = "application/json";
  const response = await fetch(`https://api.cloudflare.com/client/v4/accounts/${account}/workers${path}`,
    { method, headers, body, redirect: "error", signal: AbortSignal.timeout(30000) });
  if (!response.ok) throw Error(`Cloudflare ${method} ${path}: ${response.status}`);
  const result = await response.json();
  if (!result.success) throw Error(`Cloudflare rejected ${method} ${path}`);
  return result.result;
}

async function current() {
  const { deployments } = await api(`${worker}/deployments`);
  const versions = deployments[0].versions;
  if (versions.length !== 1 || versions[0].percentage !== 100 || !/^[0-9a-f-]{36}$/.test(versions[0].version_id)) {
    throw Error("Unexpected deployment state");
  }
  return versions[0].version_id;
}

async function upload() {
  const session = await api(`${worker}/assets-upload-session`, "POST", JSON.stringify({ manifest }));
  if (!session.jwt) throw Error("Missing upload session");
  let completion = session.buckets.length ? null : session.jwt;
  for (const bucket of session.buckets) {
    const form = new FormData();
    for (const hash of bucket) {
      if (!assets.has(hash)) throw Error("Cloudflare requested an unknown asset");
      form.append(hash, assets.get(hash), hash);
    }
    const result = await api("/assets/upload?base64=true", "POST", form, session.jwt);
    if (result?.jwt) completion = result.jwt;
  }
  if (!completion) throw Error("Incomplete asset upload");
  return completion;
}

export async function deploy(mode) {
  if (mode === "preview") {
    console.log(`Prepared ${files.length} assets; no Cloudflare requests made.`);
    return;
  }
  const { CLOUDFLARE_ACCOUNT_ID: account, CLOUDFLARE_API_TOKEN: token } = process.env;
  if (!["check", "publish"].includes(mode) || !/^[a-f0-9]{32}$/.test(account) || !token) {
    throw Error("Expected check or publish and Cloudflare release environment credentials");
  }
  const settings = await api(`${worker}/settings`);
  if (settings.bindings?.length || settings.compatibility_date !== "2026-01-01") {
    throw Error("Worker configuration has changed; review it before publishing");
  }
  const previous = await current();
  if (mode === "check") {
    console.log(`Current Cloudflare version: ${previous}`);
    await appendFile(process.env.GITHUB_OUTPUT, `previous=${previous}\n`);
    return;
  }
  if (previous !== process.env.PREVIOUS_VERSION) throw Error("Production changed after preflight");
  const jwt = await upload();
  if (previous !== await current()) throw Error("Concurrent deployment");
  const metadata = {
    compatibility_date: settings.compatibility_date,
    assets: { jwt, config: { html_handling: "auto-trailing-slash", not_found_handling: "none" } },
  };
  const form = new FormData();
  form.append("metadata", new Blob([JSON.stringify(metadata)], { type: "application/json" }));
  await api(worker, "PUT", form);
  console.log(`Published afterf12-site. Previous version for rollback: ${previous}`);
  const expected = await readFile(new URL("../../site/index.html", import.meta.url), "utf8");
  for (let attempt = 0; attempt < 6; attempt++) {
    const live = await fetch(`https://afterf12.en3rypt.com/?release=${manifest["/index.html"].hash}`,
      { redirect: "error", signal: AbortSignal.timeout(15000) });
    if (live.ok && await live.text() === expected) {
      console.log("Production homepage matches this release.");
      return;
    }
    await delay(5000);
  }
  throw Error("Production homepage did not match the release; check Cloudflare deployments");
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) await deploy(process.argv[2]);
