import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach } from 'vitest';
import { resetServerState } from '../offline/server';

afterEach(() => {
  cleanup();
  resetServerState();
});
import '../i18n/more';
