import { describe, expect, it } from "vitest";
import { apiPath, appPath, stripBasePath } from "./basePath";

describe("base path", () => {
  it("keeps root deployments unchanged", () => {
    expect(appPath("session/x", "")).toBe("/session/x");
    expect(apiPath("events", "")).toBe("/api/events");
  });

  it("prefixes browser and API paths", () => {
    expect(appPath("session/x", "/moss")).toBe("/moss/session/x");
    expect(apiPath("events", "/moss")).toBe("/moss/api/events");
  });

  it("only strips the configured path segment", () => {
    expect(stripBasePath("/moss/session/x", "/moss")).toBe("/session/x");
    expect(stripBasePath("/moss", "/moss")).toBe("/");
    expect(stripBasePath("/mossy/session/x", "/moss")).toBeNull();
  });
});
