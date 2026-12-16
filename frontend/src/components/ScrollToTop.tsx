
import React, { useState, useEffect } from "react";
import { Button } from "@/components/ui/button";
import { ChevronUp } from "lucide-react";
import { useI18n } from "@/lib/i18n";

export default React.memo(function ScrollToTop() {
  const { t } = useI18n();
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const main = document.querySelector("main");
    if (!main) return;
    const onScroll = () => {
      // Near the bottom the button would sit on top of bottom-anchored
      // actions (e.g. pagination prev/next on mobile) — hide it there.
      const nearBottom = main.scrollHeight - main.scrollTop - main.clientHeight < 160;
      setVisible(main.scrollTop > 300 && !nearBottom);
    };
    main.addEventListener("scroll", onScroll, { passive: true });
    return () => main.removeEventListener("scroll", onScroll);
  }, []);

  if (!visible) return null;

  return (
    <Button
      variant="outline"
      size="icon"
      onClick={() => document.querySelector("main")?.scrollTo({ top: 0, behavior: "smooth" })}
      className="fixed bottom-6 right-6 z-(--z-scroll-to-top) size-11 rounded-full shadow-lg bg-background/80 hover:text-foreground transition-colors"
      aria-label={t("common.scroll_to_top")}
    >
      <ChevronUp className="size-4" />
    </Button>
  );
});
