export type UISettings = {
  notificationRetentionDays: number;
  homeSections: string[];
  restoreTabs: boolean;
  newsFeedURL: string;
};

export const defaultUISettings: UISettings = {
  notificationRetentionDays: 30,
  homeSections: ["tasks", "projects", "news"],
  restoreTabs: true,
  newsFeedURL: "",
};

export class UISettingsConflictError extends Error {
  constructor(readonly latest: UISettings) {
    super("Settings changed on the server. Review the latest version before saving again.");
  }
}
