import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { SoundControls } from "./SoundControls";
import { sound } from "./sound";

afterEach(cleanup);

test("mutes and sets both volumes", () => {
  render(<SoundControls />);
  const mute = screen.getByRole("button", { name: "Mute" });
  expect(mute.getAttribute("aria-pressed")).toBe("false");
  fireEvent.click(mute);
  expect(mute.getAttribute("aria-pressed")).toBe("true");
  fireEvent.click(mute);

  const music = screen.getByLabelText<HTMLInputElement>("Music");
  fireEvent.change(music, { target: { value: "20" } });
  fireEvent.change(screen.getByLabelText("Effects"), { target: { value: "35" } });
  expect(music.value).toBe("20");
  expect(sound.settings).toEqual({ muted: false, music: 0.2, effects: 0.35 });
});

test("the arrow keys of a slider do not reach the map", () => {
  const heard = vi.fn();
  window.addEventListener("keydown", heard);
  render(<SoundControls />);
  fireEvent.keyDown(screen.getByLabelText("Music"), { key: "ArrowLeft" });
  expect(heard).not.toHaveBeenCalled();
  window.removeEventListener("keydown", heard);
});
