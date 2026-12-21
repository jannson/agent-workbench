const configuredBasePath = () => {
  if (typeof document === "undefined") return "";
  return (
    document
      .querySelector<HTMLMetaElement>('meta[name="agent-workbench-base-path"]')
      ?.content.replace(/\/$/, "") ?? ""
  );
};

export const basePath = configuredBasePath();

export function appPath(path = "", base = basePath): string {
  const clean = path.replace(/^\/+/, "");
  const prefix = base ? base.replace(/\/$/, "") : "";
  return clean ? `${prefix}/${clean}` : `${prefix}/`;
}

export function apiPath(path: string, base = basePath): string {
  return appPath(`api/${path.replace(/^\/+/, "")}`, base);
}

export function stripBasePath(
  pathname: string,
  base = basePath,
): string | null {
  const prefix = base ? base.replace(/\/$/, "") : "";
  if (!prefix) return pathname;
  if (pathname === prefix) return "/";
  if (!pathname.startsWith(prefix + "/")) return null;
  return pathname.slice(prefix.length) || "/";
}
