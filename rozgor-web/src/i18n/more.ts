import { addStrings } from './index';
import { uzMore } from './uz.more';

/**
 * Imported with every lazily loaded screen (app/App.tsx): adds the strings only those screens use
 * (uz.more.ts) to the dictionary. A plain side effect on evaluation, so the strings are there before
 * the screen renders.
 */
addStrings('uz', uzMore);
