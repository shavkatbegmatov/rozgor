import { useProperties, useUtilityServices } from '../../api/utilities';
import type { Property, UtilityService } from '../../api/types';

const NO_PROPERTIES: Property[] = [];
const NO_SERVICES: UtilityService[] = [];

/** Properties and services together: most utilities screens need both before they can show anything. */
export function usePropertiesAndServices(hid: number) {
  const properties = useProperties(hid);
  const services = useUtilityServices(hid);
  return {
    properties: properties.data ?? NO_PROPERTIES,
    services: services.data ?? NO_SERVICES,
    error: properties.error ?? services.error,
    isPending: properties.isPending || services.isPending,
    refetch: () => void Promise.all([properties.refetch(), services.refetch()]),
  };
}
