
import { cn } from "@/lib/utils";

export function PageHeader({ title, subtitle, eyebrow, icon, meta, breadcrumb, children, className }: {
  title: React.ReactNode;
  subtitle?: React.ReactNode;
  eyebrow?: React.ReactNode;
  icon?: React.ReactNode;
  meta?: React.ReactNode;
  /** Route trail rendered above the title; replaces the old shell breadcrumb bar. */
  breadcrumb?: React.ReactNode;
  children?: React.ReactNode;
  className?: string;
}) {
  return (
    <div
      data-slot="page-header"
      className={cn(
        "relative flex flex-col gap-2 border-b border-border/65 pb-2.5 sm:flex-row sm:items-start sm:justify-between sm:pb-3",
        className,
      )}
    >
      <div className="flex min-w-0 max-w-full items-center gap-x-3">
        {icon && <div className="icon-well size-9 border border-border/70 bg-card text-foreground">{icon}</div>}
        <div className="min-w-0">
          {breadcrumb && <div className="mb-1 min-w-0">{breadcrumb}</div>}
          {eyebrow !== undefined && eyebrow !== null && (
            <div className="mono-eyebrow text-muted-foreground mb-0.5">{eyebrow}</div>
          )}
          <h1 className="break-words text-page-title font-semibold leading-tight tracking-tight text-foreground sm:truncate">{title}</h1>
          <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5">
            {subtitle && <p className="min-w-0 break-words text-compact text-muted-foreground">{subtitle}</p>}
            {meta && <span className="text-compact text-muted-foreground">·</span>}
            {meta && <span className="mono-cell text-compact text-muted-foreground">{meta}</span>}
          </div>
        </div>
      </div>
      {children && <div className="flex w-full max-w-full min-w-0 shrink-0 flex-wrap items-center gap-1.5 sm:w-auto sm:justify-end sm:pt-0.5">{children}</div>}
    </div>
  );
}
