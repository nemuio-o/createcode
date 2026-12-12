import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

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

  return { ...dirs, CREATECODE_SECRETS_BACKEND: "file" };
}

export function isolatedGoEnv(root) {
  const profileEnv = isolatedProfileEnv(root);
  const caches = JSON.parse(execFileSync("go", ["env", "-json", "GOPATH", "GOMODCACHE", "GOCACHE"], { encoding: "utf8" }));
  return {
    ...profileEnv,
    GOPATH: path.join(profileEnv.HOME, "go"),
    GOMODCACHE: caches.GOMODCACHE,

    GOCACHE: caches.GOCACHE,
  };
}

export function assertProfileEnv(env) {
  for (const name of ["HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA"]) {
    const value = env[name];
    if (!value) throw new Error(`Refusing to start a createcode process: ${name} is not set to a temporary directory.`);
    assertInsideTempDir(name, value);
  }
  return env;
}

