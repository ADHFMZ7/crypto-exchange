import React, { createContext, useContext, useEffect, useMemo, useState } from "react";

/**
 * Which look the app wears, as three independent axes (see styles/themes.css).
 * Light or dark stays with useTheme; every option here has both.
 */
export const LOOKS = ["original", "terminal", "paper", "slate"] as const;
export type Look = (typeof LOOKS)[number];

export type StyleChoice = {
  palette: Look;
  surface: Look;
  type: Look;
};

type StyleContextValue = StyleChoice & {
  set: (axis: keyof StyleChoice, look: Look) => void;
  preset: (look: Look) => void;
};

const STORAGE_KEY = "crypto-exchange-style";
const DEFAULT: StyleChoice = { palette: "original", surface: "original", type: "original" };

const StyleContext = createContext<StyleContextValue | undefined>(undefined);

function load(): StyleChoice {
  try {
    const stored = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "{}");
    const pick = (v: unknown): Look => (LOOKS.includes(v as Look) ? (v as Look) : "original");
    return { palette: pick(stored.palette), surface: pick(stored.surface), type: pick(stored.type) };
  } catch {
    return DEFAULT;
  }
}

export const StyleProvider: React.FC<React.PropsWithChildren> = ({ children }) => {
  const [choice, setChoice] = useState<StyleChoice>(load);

  useEffect(() => {
    const root = document.documentElement.dataset;
    root.palette = choice.palette;
    root.surface = choice.surface;
    root.type = choice.type;
    localStorage.setItem(STORAGE_KEY, JSON.stringify(choice));
  }, [choice]);

  const value = useMemo(
    () => ({
      ...choice,
      set: (axis: keyof StyleChoice, look: Look) => setChoice((prev) => ({ ...prev, [axis]: look })),
      preset: (look: Look) => setChoice({ palette: look, surface: look, type: look })
    }),
    [choice]
  );

  return <StyleContext.Provider value={value}>{children}</StyleContext.Provider>;
};

export const useStyle = (): StyleContextValue => {
  const ctx = useContext(StyleContext);
  if (!ctx) {
    throw new Error("useStyle must be used within StyleProvider");
  }
  return ctx;
};
