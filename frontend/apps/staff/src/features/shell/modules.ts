import type { IconName } from "@techshop/ui/components";

/**
 * Staff portal modules as they appear in the sidebar. `permission` hides a module from people
 * who can't use it (the API enforces it regardless). Every module is backed by the API.
 */
export type StaffModule = {
  label: string;
  href: string;
  icon: IconName;
  permission: string;
};
export type ModuleGroup = { title: string; modules: StaffModule[] };

export const moduleGroups: ModuleGroup[] = [
  {
    title: "Operations",
    modules: [
      {
        label: "Orders",
        href: "/orders",
        icon: "receipt",
        permission: "orders.view",
      },
      {
        label: "Catalogue",
        href: "/catalogue",
        icon: "tag",
        permission: "catalog.view",
      },
      {
        label: "Inventory",
        href: "/inventory",
        icon: "box",
        permission: "inventory.view",
      },
      {
        label: "Warehouse",
        href: "/warehouse",
        icon: "building",
        permission: "fulfilment.pick",
      },
      {
        label: "Dispatch",
        href: "/dispatch",
        icon: "truck",
        permission: "dispatch.view",
      },
      {
        label: "Customer support",
        href: "/support",
        icon: "support",
        permission: "support.view",
      },
      {
        label: "Returns",
        href: "/returns",
        icon: "returns",
        permission: "returns.manage",
      },
    ],
  },
  {
    title: "Marketplace & B2B",
    modules: [
      {
        label: "Vendors",
        href: "/vendors",
        icon: "store",
        permission: "vendors.view",
      },
      {
        label: "B2B accounts",
        href: "/b2b",
        icon: "briefcase",
        permission: "business.view",
      },
      {
        label: "Purchasing",
        href: "/purchasing",
        icon: "file",
        permission: "purchasing.view",
      },
    ],
  },
  {
    title: "Finance & risk",
    modules: [
      {
        label: "Finance",
        href: "/finance",
        icon: "wallet",
        permission: "finance.view",
      },
      {
        label: "Risk & fraud",
        href: "/risk",
        icon: "shield",
        permission: "risk.view",
      },
    ],
  },
  {
    title: "Growth",
    modules: [
      {
        label: "Marketing",
        href: "/marketing",
        icon: "bolt",
        permission: "marketing.view",
      },
      {
        label: "Content",
        href: "/content",
        icon: "grid",
        permission: "content.edit",
      },
      {
        label: "Search",
        href: "/search-tuning",
        icon: "search",
        permission: "search.manage",
      },
      {
        label: "Analytics",
        href: "/analytics",
        icon: "chart",
        permission: "analytics.view",
      },
    ],
  },
  {
    title: "Services",
    modules: [
      {
        label: "Warranty & repairs",
        href: "/warranty",
        icon: "wrench",
        permission: "aftersales.manage",
      },
      {
        label: "Trade-ins",
        href: "/trade-ins",
        icon: "swap",
        permission: "aftersales.manage",
      },
      {
        label: "Car sales",
        href: "/cars",
        icon: "car",
        permission: "cars.view",
      },
      {
        label: "Point of sale",
        href: "/pos",
        icon: "card",
        permission: "pos.sell",
      },
    ],
  },
  {
    title: "Organisation",
    modules: [
      {
        label: "HR & staff",
        href: "/hr",
        icon: "users",
        permission: "hr.view",
      },
      {
        label: "Admin console",
        href: "/admin",
        icon: "lock",
        permission: "admin.users",
      },
      {
        label: "IT tools",
        href: "/it",
        icon: "settings",
        permission: "it.flags",
      },
    ],
  },
];

/** The groups and modules a person may open, given their permission list. */
export function visibleGroups(permissions: readonly string[]): ModuleGroup[] {
  const has = new Set(permissions);
  return moduleGroups
    .map((g) => ({
      ...g,
      modules: g.modules.filter((m) => has.has(m.permission)),
    }))
    .filter((g) => g.modules.length > 0);
}

export const moduleByHref = (href: string) =>
  moduleGroups.flatMap((g) => g.modules).find((m) => m.href === href);
