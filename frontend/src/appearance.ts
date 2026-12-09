export const themeKey = 'mantine-color-scheme-value';

export function readPreference(key: string) {
  try { return localStorage.getItem(key); } catch { return null; }
}

export function savePreference(key: string, value: string) {
  try { localStorage.setItem(key, value); } catch { /* Storage may be disabled. */ }
}

export function adoptLegacyTheme() {
  if (readPreference(themeKey) !== null) return;
  const old = readPreference('mantine-color-scheme');
  if (old === 'light' || old === 'dark') savePreference(themeKey, old);
}
