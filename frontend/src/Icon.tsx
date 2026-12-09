import type { LucideIcon } from 'lucide-react';

export function Icon({ glyph: Glyph, size = 16 }: { glyph: LucideIcon; size?: number }) {
  return <Glyph size={size} strokeWidth={1.75} aria-hidden="true" focusable="false" className="ui-icon" />;
}
