import type { QueryClient } from "@tanstack/react-query";

import { refreshQueries } from "@/lib/query/client";
import { queryKeys } from "@/lib/query/keys";

export type BulkDeleteFindingVariables = {
  ids: string[];
};

export function invalidateBulkDeleteQueries(queryClient: QueryClient, { ids }: BulkDeleteFindingVariables) {
  return Promise.all([
    refreshQueries(queryClient, { queryKey: queryKeys.findingsPageAll() }),
    refreshQueries(queryClient, { queryKey: queryKeys.findingGroupsAll() }),
    refreshQueries(queryClient, { queryKey: queryKeys.findingAssetTreeAll() }),
    refreshQueries(queryClient, { queryKey: queryKeys.findingStats() }),
    ...ids.map((id) => refreshQueries(queryClient, { queryKey: queryKeys.getFindingAll(id) })),
  ]);
}
