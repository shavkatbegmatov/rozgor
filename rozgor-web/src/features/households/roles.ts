import type { Role } from '../../api/types';
import type { MessageKey } from '../../i18n';

export const ROLE_KEY: Record<Role, MessageKey> = {
  owner: 'role.owner',
  adult: 'role.adult',
  child: 'role.child',
  viewer: 'role.viewer',
  proxy: 'role.proxy',
};
