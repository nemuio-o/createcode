// Fail-closed isolation shared by the UI/E2E launchers.
//
// Every createcode process these scripts start must keep HOME, USERPROFILE,
// APPDATA, LOCALAPPDATA, XDG_* and the credential store inside the OS temporary
// directory, so a check can never read or write the real user profile, the real
// ~/.createcode, the Windows DPAPI/Credential Manager, or the OS keychain.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

/** Abort unless dir resolves inside os.tmpdir(). Returns the absolute path. */
export function assertInsideTempDir(label, dir) {
  const temp = path.resolve(os.tmpdir());
  const target = path.resolve(dir);
  const relative = path.relative(temp, target);
  const inside = relative === "" || (relative !== ".." && !relative.startsWith(".." + path.sep) && !path.isAbsolute(relative));
  if (!inside) {
    throw new Error(
      `Refusing to start a createcode process: ${label} = ${target} is outside the temporary directory ${temp}. ` +
        "UI/E2E checks must never write to the real user profile (APPDATA, LOCALAPPDATA, ~/.createcode, DPAPI, keychain).",
    );
  }
  return target;
}

/**
 * Create a fresh, temp-only profile under root and return the env vars that
 * point a createcode child at it. Throws if root (or any derived dir) is not
 * inside os.tmpdir().
 */
export function isolatedProfileEnv(root) {
  const base = assertInsideTempDir("isolation root", root);
  const home = path.join(base, "home");
  const dirs = {
    HOME: home,
    USERPROFILE: home,
    APPDATA: path.join(base, "appdata"),
    LOCALAPPDATA: path.join(base, "localappdata"),
    XDG_CONFIG_HOME: path.join(base, "xdg-config"),
    XDG_DATA_HOME: path.join(base, "xdg-data"),
    XDG_CACHE_HOME: path.join(base, "xdg-cache"),
  };
  for (const dir of new Set(Object.values(dirs))) fs.mkdirSync(dir, { recursive: true });
  for (const [name, dir] of Object.entries(dirs)) assertInsideTempDir(name, dir);
  // testing.Testing() is false for the shipped binary, so the default "auto"
  // backend would prefer the Windows Credential Manager. Force the file backend
  // so the master key stays beside the temp secrets file.
  return { ...dirs, CREATECODE_SECRETS_BACKEND: "file" };
}

/**
 * For launchers that run `go test`/`go build`/`go test -c`. The Go toolchain
 * derives GOPATH from HOME, so overriding HOME without pinning the caches makes
 * it lose the module cache and try to fetch dependencies. Keep the module cache
 * and the build cache from the host.
 */
export function isolatedGoEnv(root) {
  const profileEnv = isolatedProfileEnv(root);
  const caches = JSON.parse(execFileSync("go", ["env", "-json", "GOPATH", "GOMODCACHE", "GOCACHE"], { encoding: "utf8" }));
  return {
    ...profileEnv,
    GOPATH: path.join(profileEnv.HOME, "go"),
    GOMODCACHE: caches.GOMODCACHE,
    // The build cache holds compiler output only, not profile data; reusing it
    // keeps `go test` startup inside the launchers' readiness timeouts.
    GOCACHE: caches.GOCACHE,
  };
}

/** Final check on a merged child env: fail closed if the profile vars escaped temp. */
export function assertProfileEnv(env) {
  for (const name of ["HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA"]) {
    const value = env[name];
    if (!value) throw new Error(`Refusing to start a createcode process: ${name} is not set to a temporary directory.`);
    assertInsideTempDir(name, value);
  }
  return env;
}
