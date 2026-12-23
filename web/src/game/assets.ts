import type manifest from "../../public/assets/manifest.json";

/** The logical names of the assets. Code uses only these, so the files behind them can change. */
export type AssetName = keyof typeof manifest;
export type Manifest = Readonly<Record<AssetName, string>>;

const ROOT = `${import.meta.env.BASE_URL}assets/`;

export const MANIFEST_URL = `${ROOT}manifest.json`;

export function assetUrl(files: Manifest, name: AssetName): string {
  return ROOT + files[name];
}
