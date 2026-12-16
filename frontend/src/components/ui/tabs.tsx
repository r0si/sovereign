import { Tabs as TabsPrimitive } from "@base-ui/react/tabs"

import { cn } from "@/lib/utils"

function Tabs({ className, ...props }: TabsPrimitive.Root.Props) {
  return <TabsPrimitive.Root data-slot="tabs" className={cn("flex flex-col gap-4", className)} {...props} />
}

type TabsListProps = TabsPrimitive.List.Props & {
  variant?: "toolbar" | "sidebar"
  /** Pin the rail under the top bar while the panel scrolls. */
  sticky?: boolean
}

function TabsList({ className, variant = "toolbar", sticky = false, ...props }: TabsListProps) {
  return (
    <TabsPrimitive.List
      data-slot="tabs-list"
      className={cn(
        variant === "sidebar"
          ? "flex h-auto min-h-0 w-full flex-col items-stretch gap-1 overflow-visible border-0 bg-transparent p-0 text-muted-foreground shadow-none"
          : "relative isolate inline-flex h-auto min-h-11 max-w-full flex-wrap items-center justify-start gap-0 overflow-visible rounded-full border border-border/70 border-solid bg-muted/60 p-0.5 text-muted-foreground shadow-xs sm:min-h-9 sm:p-1",
        sticky && "sticky top-0 z-10",
        className
      )}
      {...props}
    />
  )
}

function TabsTrigger({ className, ...props }: TabsPrimitive.Tab.Props) {
  return (
    <TabsPrimitive.Tab
      data-slot="tabs-trigger"
      className={cn(
        "inline-flex min-h-11 shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-none border-0 px-3 py-2 text-compact font-medium transition-colors outline-none first:rounded-l-md last:rounded-r-md hover:bg-card/70 hover:text-foreground focus-visible:z-10 focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:pointer-events-none disabled:opacity-50 data-[selected]:bg-card data-[selected]:text-foreground data-[selected]:shadow-xs sm:min-h-0 sm:py-1.5",
        className
      )}
      {...props}
    />
  )
}

function TabsContent({ className, ...props }: TabsPrimitive.Panel.Props) {
  return (
    <TabsPrimitive.Panel
      data-slot="tabs-content"
      className={cn(
        "mt-0 outline-none focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/50",
        className
      )}
      {...props}
    />
  )
}

export { Tabs, TabsList, TabsTrigger, TabsContent }
