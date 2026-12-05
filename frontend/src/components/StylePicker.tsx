import React, { useState } from "react";
import { LOOKS, type Look, type StyleChoice, useStyle } from "../hooks/useStyle";
import { useTheme } from "../hooks/useTheme";

const AXES: { axis: keyof StyleChoice; label: string }[] = [
  { axis: "palette", label: "Colours" },
  { axis: "surface", label: "Surfaces" },
  { axis: "type", label: "Type" }
];

const NAME: Record<Look, string> = {
  original: "Original",
  terminal: "Terminal",
  paper: "Paper",
  slate: "Slate"
};

/** Floating control for comparing looks and mixing parts of each. */
export const StylePicker: React.FC = () => {
  const [open, setOpen] = useState(false);
  const style = useStyle();
  const { theme, toggle } = useTheme();

  return (
    <div className="style-picker">
      {open && (
        <div className="style-picker-card" role="dialog" aria-label="Style options">
          <div className="style-picker-row">
            <span className="style-picker-label">Presets</span>
            <div className="style-picker-presets">
              {LOOKS.map((look) => (
                <button key={look} type="button" className="ghost-button" onClick={() => style.preset(look)}>
                  {NAME[look]}
                </button>
              ))}
            </div>
          </div>
          {AXES.map(({ axis, label }) => (
            <div className="style-picker-row" key={axis}>
              <span className="style-picker-label">{label}</span>
              <div className="segmented" role="group" aria-label={label}>
                {LOOKS.map((look) => (
                  <button
                    key={look}
                    type="button"
                    className={style[axis] === look ? "segment segment-on" : "segment"}
                    aria-pressed={style[axis] === look}
                    onClick={() => style.set(axis, look)}
                  >
                    {NAME[look]}
                  </button>
                ))}
              </div>
            </div>
          ))}
          <div className="style-picker-row">
            <span className="style-picker-label">Mode</span>
            <div className="segmented" role="group" aria-label="Mode">
              {(["dark", "light"] as const).map((mode) => (
                <button
                  key={mode}
                  type="button"
                  className={theme === mode ? "segment segment-on" : "segment"}
                  aria-pressed={theme === mode}
                  onClick={() => theme !== mode && toggle()}
                >
                  {mode === "dark" ? "Dark" : "Light"}
                </button>
              ))}
            </div>
          </div>
        </div>
      )}
      <div style={{ display: "flex", justifyContent: "flex-end" }}>
        <button
          type="button"
          className="style-picker-toggle"
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
        >
          {open ? "Close" : `Style: ${style.palette === style.surface && style.surface === style.type ? NAME[style.palette] : "Mixed"}`}
        </button>
      </div>
    </div>
  );
};
