// One name per route (how a transfer travels), the same in Devices,
// Transfers, Send and Statistics: "lan" reads "Local network".
import { useI18n } from "#imports";

export function useRouteName() {
  const { $t, $has } = useI18n();
  return (route?: string | null) => (!route ? "" : String($has(`route.${route}`) ? $t(`route.${route}`) : route));
}
