/**
 * The Russian pack: every Russian string of the app, the main dictionary's and the lazy areas'.
 * One lazy chunk, fetched only for a user whose language is `ru` (index.ts loadLocale); it is never
 * imported statically, so the initial bundle carries none of it. Each part has exactly the keys of
 * its Uzbek source (the type says so, i18n.test.ts checks the placeholders).
 */
import { ruCore } from './ru.core';
import { ruMore } from './ru.more';
import { ruKids } from './ru.kids';
import { ruSmart } from './ru.smart';
import { ruOffline } from './ru.offline';
import { ruUtil } from '../features/utilities/strings.ru';
import { ruPlan } from '../features/planning/strings.ru';
import { ruCircle } from '../features/circles/strings.ru';
import { ruGift } from '../features/gifts/strings.ru';
import { ruPocket } from '../features/pocket/strings.ru';
import { ruShared } from '../features/sharedUtilities/strings.ru';
import { ruExpert } from '../features/expert/strings.ru';
import { ruShop } from '../features/shopping/strings.ru';

export const ru = {
  ...ruCore,
  ...ruMore,
  ...ruKids,
  ...ruSmart,
  ...ruOffline,
  ...ruUtil,
  ...ruPlan,
  ...ruCircle,
  ...ruGift,
  ...ruPocket,
  ...ruShared,
  ...ruExpert,
  ...ruShop,
};
