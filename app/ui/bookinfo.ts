// The book-info dialog's data (Go `ui/bookinfo.go`): size text and the accessibility metadata
// grouped like the W3C Accessibility Metadata Display Guide.

import type { AccessibilityInfo } from "./books";
import { t } from "./i18n";
import type { MessageKey } from "./messages";

export interface InfoRow {
  label: string;
  value: string;
}
export interface InfoGroup {
  title: string;
  rows: InfoRow[];
}

export function formatBookSize(size: number): string {
  if (size <= 0) return "";
  const kib = 1024;
  const mib = kib * 1024;
  if (size >= mib) return `${(size / mib).toFixed(1)} MiB`;
  if (size >= kib) return `${(size / kib).toFixed(1)} KiB`;
  return `${size} B`;
}

const labelKeys = (table: Record<string, MessageKey>) => (value: string) => {
  const key = table[value.trim().toLowerCase()];
  return key ? t(key) : value;
};

const modeLabel = labelKeys({ textual: "a11yModeTextual", visual: "a11yModeVisual", auditory: "a11yModeAuditory", tactile: "a11yModeTactile" });
const featureLabel = labelKeys({
  alternativetext: "a11yFeatureAlternativeText",
  audiodescription: "a11yFeatureAudioDescription",
  captions: "a11yFeatureCaptions",
  transcript: "a11yFeatureTranscript",
  displaytransformability: "a11yFeatureDisplayTransformability",
  highcontrastdisplay: "a11yFeatureHighContrastDisplay",
  largeprint: "a11yFeatureLargePrint",
  longdescription: "a11yFeatureLongDescription",
  pagenavigation: "a11yFeaturePageNavigation",
  printpagenumbers: "a11yFeaturePrintPageNumbers",
  readingorder: "a11yFeatureReadingOrder",
  structuralnavigation: "a11yFeatureStructuralNavigation",
  tableofcontents: "a11yFeatureTableOfContents",
  tactilegraphics: "a11yFeatureTactileGraphics",
  braille: "a11yFeatureBraille",
  bookmarks: "a11yFeatureBookmarks",
  index: "a11yFeatureIndex",
  mathml: "a11yFeatureMathML",
  aria: "a11yFeatureARIA",
  none: "a11yFeatureNone",
  unknown: "a11yFeatureUnknown",
});
const hazardLabel = labelKeys({
  none: "a11yHazardNone",
  unknown: "a11yHazardUnknown",
  flashing: "a11yHazardFlashing",
  motionsimulation: "a11yHazardMotionSimulation",
  sound: "a11yHazardSound",
  noflashinghazard: "a11yHazardNoFlashing",
  nomotionsimulationhazard: "a11yHazardNoMotion",
  nosoundhazard: "a11yHazardNoSound",
});
const conformanceLabel = labelKeys({ "epub-a11y-1.1": "a11yConformanceEPUBA11y11", "epub-accessibility-1.1": "a11yConformanceEPUBA11y11" });
const sufficientLabel = (value: string) => {
  const parts = value.split(",").map((p) => p.trim()).filter(Boolean).map(modeLabel);
  return parts.length ? parts.join("+") : value;
};

const VISUAL = new Set(["alternativetext", "longdescription", "displaytransformability", "highcontrastdisplay", "largeprint", "tactilegraphics"]);
const AUDITORY = new Set(["audiodescription", "captions", "transcript"]);
const NAVIGATION = new Set(["pagenavigation", "printpagenumbers", "readingorder", "structuralnavigation", "tableofcontents", "bookmarks", "index"]);

/** Ways of reading · visual · read-aloud · navigation · other · hazards · conformance · summary. */
export function buildAccessibilityGroups(acc: AccessibilityInfo): InfoGroup[] {
  const sep = t("accessibilityListSeparator");
  const groups: InfoGroup[] = [];
  const group = (title: string, rows: [string, string][]) => {
    const kept = rows.filter(([, value]) => value.trim() !== "").map(([label, value]) => ({ label, value }));
    if (kept.length) groups.push({ title, rows: kept });
  };
  const list = (values: string[] | undefined, label: (v: string) => string = (v) => v) => (values ?? []).map(label).join(sep);

  group(t("accessibilityGroupReading"), [
    [t("accessibilityAccessModes"), list(acc.accessModes, modeLabel)],
    [t("accessibilitySufficient"), list(acc.accessModeSufficient, sufficientLabel)],
  ]);
  const buckets: Record<"visual" | "auditory" | "navigation" | "other", string[]> = { visual: [], auditory: [], navigation: [], other: [] };
  for (const f of acc.accessibilityFeatures ?? []) {
    const key = f.trim().toLowerCase();
    const bucket = VISUAL.has(key) ? "visual" : AUDITORY.has(key) ? "auditory" : NAVIGATION.has(key) ? "navigation" : "other";
    buckets[bucket].push(featureLabel(f));
  }
  const features = t("accessibilityFeatures");
  group(t("accessibilityGroupVisual"), [[features, buckets.visual.join(sep)]]);
  group(t("accessibilityGroupAuditory"), [[features, buckets.auditory.join(sep)]]);
  group(t("accessibilityGroupNavigation"), [[features, buckets.navigation.join(sep)]]);
  group(t("accessibilityGroupOther"), [[features, buckets.other.join(sep)]]);
  group(t("accessibilityGroupHazards"), [[t("accessibilityHazards"), list(acc.accessibilityHazards, hazardLabel)]]);
  group(t("accessibilityGroupConformance"), [
    [t("accessibilityConformsTo"), list(acc.conformsTo, conformanceLabel)],
    [t("accessibilityCertifiedBy"), list(acc.certifiedBy)],
    [t("accessibilityCertifierCredential"), list(acc.certifierCredential)],
    [t("accessibilityCertifierReport"), list(acc.certifierReport)],
    [t("accessibilityAPI"), list(acc.accessibilityAPI)],
    [t("accessibilityControl"), list(acc.accessibilityControl)],
  ]);
  group(t("accessibilityGroupSummary"), [[t("accessibilitySummary"), (acc.accessibilitySummary ?? "").trim()]]);
  return groups;
}
