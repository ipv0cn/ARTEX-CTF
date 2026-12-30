import * as React from "react";

import { ChallengeEditQuery } from "@/components/ctf/challenge-edit-query";

export default function CtfChallengeViewEditPage() {
  return (
    <React.Suspense fallback={null}>
      <ChallengeEditQuery />
    </React.Suspense>
  );
}
