import '@testing-library/jest-dom/vitest';
import { cleanup, configure } from '@testing-library/react';
import { afterEach } from 'vitest';
import { resetServerState } from '../offline/server';

// Each failed look of findBy… / waitFor prints the whole page into its error: on a large screen and a
// busy machine the default second is gone after a few looks, though the text came in time.
configure({ asyncUtilTimeout: 3000 });

afterEach(() => {
  cleanup();
  resetServerState();
});
import '../i18n/more';
