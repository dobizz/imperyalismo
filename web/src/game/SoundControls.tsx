import { type KeyboardEvent, useSyncExternalStore } from "react";
import { t } from "../i18n";
import { sound } from "./sound";

/** Mute, and the volume of music and effects. */
export function SoundControls() {
  const settings = useSyncExternalStore(sound.subscribe, () => sound.settings);
  return (
    <>
      <button
        type="button"
        className="button quiet"
        aria-pressed={settings.muted}
        onClick={() => sound.change({ muted: !settings.muted })}
      >
        {t("map.mute")}
      </button>
      <details>
        <summary>{t("map.volume")}</summary>
        <Volume
          id="music-volume"
          label={t("map.music")}
          value={settings.music}
          onChange={(music) => sound.change({ music })}
        />
        <Volume
          id="effects-volume"
          label={t("map.effects")}
          value={settings.effects}
          onChange={(effects) => sound.change({ effects })}
        />
      </details>
    </>
  );
}

interface VolumeProps {
  id: string;
  label: string;
  value: number;
  onChange: (value: number) => void;
}

function Volume({ id, label, value, onChange }: VolumeProps) {
  // The arrow keys also move the map, which listens on the window.
  const keep = (event: KeyboardEvent) => event.stopPropagation();
  return (
    <>
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        type="range"
        min={0}
        max={100}
        step={5}
        value={Math.round(value * 100)}
        onKeyDown={keep}
        onChange={(event) => onChange(Number(event.currentTarget.value) / 100)}
      />
    </>
  );
}
