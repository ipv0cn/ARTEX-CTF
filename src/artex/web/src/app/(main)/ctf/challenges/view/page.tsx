import * as React from "react";

import { ChallengeWorkbenchQuery } from "@/components/ctf/challenge-workbench-query";

export default function CtfChallengeViewPage() {
  return (
    <React.Suspense fallback={null}>
      <ChallengeWorkbenchQuery />
    </React.Suspense>
  );
}
