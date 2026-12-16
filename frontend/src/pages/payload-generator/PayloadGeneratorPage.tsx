import { registerFragment } from "@/lib/i18n";
import { enGenerate } from "@/lib/i18n/fragments/en.generate";
import { enListeners } from "@/lib/i18n/fragments/en.listeners";
registerFragment(enGenerate);
registerFragment(enListeners);

import { lazy, Suspense } from "react";

import { useI18n } from "@/lib/i18n";
import { PageContainer } from "@/components/ui/page-container";

const GeneratePayloadWorkspace = lazy(() => import("./components/GeneratePayloadWorkspace"));

export default function GeneratePage() {
  const { t } = useI18n();

  return (
    <PageContainer title={t("generate.title")} subtitle={t("generate.subtitle")}>
      <Suspense fallback={null}><GeneratePayloadWorkspace /></Suspense>
    </PageContainer>
  );
}
