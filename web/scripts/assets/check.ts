const ALLOWED_LICENCES = ["Original work", "CC0 1.0", "CC BY 4.0"];

/** Returns what is wrong with the asset directory, or nothing if all is well. */
export function checkAssets(
  files: readonly string[],
  manifest: Readonly<Record<string, string>>,
  licences: string,
): string[] {
  const problems: string[] = [];
  const licensed = new Set<string>();
  for (const [, file = "", source, author, licence = ""] of licences.matchAll(
    /^\| `(.+?)` *\|(.*?)\|(.*?)\|(.*?)\|$/gm,
  )) {
    if (licensed.has(file)) {
      problems.push(`${file} has two licence entries`);
    }
    licensed.add(file);
    if (!source?.trim() || !author?.trim()) {
      problems.push(`${file} has a licence entry without a source or author`);
    }
    if (!ALLOWED_LICENCES.some((allowed) => licence.trim().startsWith(allowed))) {
      problems.push(`${file} has a licence that is not allowed: ${licence.trim()}`);
    }
  }
  const present = new Set(files);
  problems.push(
    ...files.filter((file) => !licensed.has(file)).map((file) => `${file} has no licence entry`),
    ...[...licensed]
      .filter((file) => !present.has(file))
      .map((file) => `${file} has a licence entry but does not exist`),
  );
  for (const [name, file] of Object.entries(manifest)) {
    if (!present.has(file)) {
      problems.push(`${name} has no file: ${file}`);
    }
  }
  const named = new Set([...Object.values(manifest), "manifest.json"]);
  problems.push(
    ...files.filter((file) => !named.has(file)).map((file) => `${file} has no logical name`),
  );
  return problems;
}
