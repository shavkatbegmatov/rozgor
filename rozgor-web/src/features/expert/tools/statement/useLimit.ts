/** How much of a review list is shown: a page at a time (`PAGE`). */
import { useState } from 'react';
import { PAGE } from './view';

export function useLimit() {
  const [limit, setLimit] = useState(PAGE);
  return { limit, more: () => setLimit((l) => l + PAGE) };
}
