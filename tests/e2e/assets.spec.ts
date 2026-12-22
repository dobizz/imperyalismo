import { expect, test } from "./fixtures";

test("the browser can read every image and sound in the manifest", async ({ page }) => {
  await page.goto("/");
  const result = await page.evaluate(async () => {
    const audio = new OfflineAudioContext(1, 1, 44_100);
    const files: string[] = Object.values(await (await fetch("/assets/manifest.json")).json());
    const broken: string[] = [];
    let images = 0;
    let sounds = 0;
    for (const file of files) {
      try {
        if (file.endsWith(".svg")) {
          const image = new Image();
          image.src = `/assets/${file}`;
          await image.decode();
          images++;
        } else if (file.endsWith(".wav")) {
          const bytes = await (await fetch(`/assets/${file}`)).arrayBuffer();
          await audio.decodeAudioData(bytes);
          sounds++;
        }
      } catch (error) {
        broken.push(`${file}: ${error}`);
      }
    }
    return { broken, images, sounds };
  });
  expect(result.broken).toEqual([]);
  expect(result.images).toBeGreaterThan(0);
  expect(result.sounds).toBeGreaterThan(0);
});
