import { createContext, useContext } from 'react';
import type { ShellKind } from './detect';
import type { TelegramWebApp } from './telegram-types';
import type { HapticKind } from './telegram';

export interface Shell {
  kind: ShellKind;
  /** Null in the browser shell, and in the Telegram shell if the SDK could not be loaded. */
  webApp: TelegramWebApp | null;
  haptic: (kind: HapticKind) => void;
}

export const browserShell: Shell = { kind: 'browser', webApp: null, haptic: () => {} };

export const ShellContext = createContext<Shell>(browserShell);

export function useShell(): Shell {
  return useContext(ShellContext);
}
