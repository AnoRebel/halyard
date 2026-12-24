// problem(error): what to tell a person about an error (utils/problem.ts).
import { useI18n } from "#imports";
import { problemOf } from "../utils/problem";

export function useProblem() {
  const { $t } = useI18n();
  return (error: string) => String($t(`problem.${problemOf(error)}`));
}
