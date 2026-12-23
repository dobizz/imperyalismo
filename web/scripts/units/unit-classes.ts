// The lines of content/units that matter here. A unit without a class is a civilian.
const KEY = /^- key: ([a-z0-9_]+)(?: *#.*)?$/;
const CLASS = /^ {2}class: ([a-z]+)(?: *#.*)?$/;

/** Reads the class of each unit type from the files of content/units. Everything else stays out. */
export function unitClasses(...files: readonly string[]): Record<string, string> {
  const classes: Record<string, string> = {};
  for (const file of files) {
    let key: string | undefined;
    for (const line of file.split("\n")) {
      key = KEY.exec(line)?.[1] ?? key;
      const found = CLASS.exec(line)?.[1];
      if (key && found) {
        classes[key] = found;
      }
    }
  }
  return classes;
}

export function encodeUnitClasses(classes: Readonly<Record<string, string>>): string {
  return `${JSON.stringify(classes, null, 2)}\n`;
}
