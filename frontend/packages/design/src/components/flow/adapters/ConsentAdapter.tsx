// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  CONSENT_DETAIL_DISPLAY_LIMITS,
  CONSENT_ONE_TIME_KEY,
  CONSENT_VALIDITY_PERIOD_KEY,
  Consent,
  ConsentAuthorizationDetail,
  ConsentCheckboxList,
  formatConsentDetailValue,
  isConsentDetailStructured,
  isConsentDetailTextClamped,
  getConsentDetailDescriptionId,
  getConsentOptionalKey,
  getConsentValidityChoices,
  getConsentValidityCustomMax,
  getConsentValidityCustomPeriod,
  getConsentValidityCustomUnits,
  getConsentValidityOptionText,
  getConsentValidityUnitLabel,
  splitConsentValidityPeriod,
  type ConsentDetailRow,
  type ConsentPurpose,
  type ConsentRenderProps,
  type ConsentValidityChoices,
  type ConsentValidityCustomPeriod,
  type ConsentValidityOption,
  type ConsentValidityOptionText,
  type ConsentValidityTextKey,
  type ConsentValidityUnit,
  useConsentDetailField,
} from '@thunderid/react';
import {cn} from '@thunderid/utils';
import {
  Alert,
  Autocomplete,
  Box,
  Button,
  Checkbox,
  Chip,
  Divider,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  MenuItem,
  Select,
  Switch,
  TextField,
  TreeView,
  Typography,
} from '@wso2/oxygen-ui';
import {
  useEffect,
  useState,
  type ChangeEvent,
  type FocusEvent,
  type JSX,
  type KeyboardEvent,
  type ReactNode,
  type SyntheticEvent,
} from 'react';
import {useTranslation} from 'react-i18next';
import getAuthorizationDetailRowLayout from '../../../utils/getAuthorizationDetailRowLayout';

type ConsentElement = ConsentPurpose['optional'][number];

// RFC 9396 authorization details arrive as one consent purpose with an optional element per detail,
// named by the detail id and carrying server-rendered display fields.
function isAuthorizationDetailPurpose(purpose: ConsentPurpose): boolean {
  return purpose.type === 'authorization_details';
}

// The SDK names its authorization detail strings `consent.authorization_details.<name>`; the Gate keeps
// the same strings as `consent:authorizationDetails.<camelName>`.
const SDK_DETAIL_TEXT_PREFIX = 'consent.authorization_details.';

function toGateDetailTextKey(key: string): string | undefined {
  if (!key.startsWith(SDK_DETAIL_TEXT_PREFIX)) return undefined;
  const name = key
    .slice(SDK_DETAIL_TEXT_PREFIX.length)
    .replace(/_([a-z])/g, (_match: string, letter: string) => letter.toUpperCase());
  return `consent:authorizationDetails.${name}`;
}

type DetailText = (key: string, params?: Record<string, string | number>, defaultValue?: string) => string;

// Resolves an SDK authorization detail string. The Gate's text, including translations the server merges
// in, wins. Otherwise the key is returned unchanged, which makes the SDK fall back to its own text, or, for
// a string the Gate draws itself, defaultValue, the SDK's wording, is used.
function useDetailText(): DetailText {
  const {t, i18n} = useTranslation();
  return (key, params, defaultValue) => {
    const gateKey = toGateDetailTextKey(key);
    if (!gateKey) return key;
    if (i18n.exists(gateKey)) return t(gateKey, params);
    return defaultValue === undefined ? key : t(gateKey, {...params, defaultValue});
  };
}

// The server sends a display name and description on each element. The SDK's element type predates them,
// so they are read off an extension of the published type rather than added to it.
type LabeledElement = ConsentElement & {displayName?: string; description?: string};

// Claims the server adds on its own. They are not user type schema attributes, so they carry no display
// name and get a readable default here.
const SYSTEM_CLAIM_LABELS: Record<string, [key: string, fallback: string]> = {
  groups: ['consent:claims.groups', 'Groups'],
  roles: ['consent:claims.roles', 'Roles'],
  ouId: ['consent:claims.ouId', 'Organization unit ID'],
  ouName: ['consent:claims.ouName', 'Organization unit name'],
  ouHandle: ['consent:claims.ouHandle', 'Organization unit handle'],
  userType: ['consent:claims.userType', 'User type'],
  userTypeHandle: ['consent:claims.userTypeHandle', 'User type handle'],
  userTypeName: ['consent:claims.userTypeName', 'User type name'],
};

function findElement(name: string, ...lists: (ConsentPurpose['optional'] | undefined)[]): LabeledElement | undefined {
  return lists.flatMap((list) => list ?? []).find((element) => element.name === name);
}

interface ElementText {
  label: string;
  description?: string;
}

type ResolveTemplate = (template: string | undefined) => string | undefined;

// A display name can be a translation reference such as `{{t(custom:user.familyName)}}`.
const TRANSLATION_REFERENCE = /^\{\{\s*t\(([^)]+)\)\s*\}\}$/;

// Resolves a display name that is a translation reference. The reference never reaches the screen: it
// resolves to its translation, and to undefined when there is none or no resolver, so the caller shows
// the raw name instead. A missing translation comes back from the resolver as its key, with colons
// converted to dots.
function resolveDisplayName(displayName: string, resolve?: ResolveTemplate): string | undefined {
  const reference = TRANSLATION_REFERENCE.exec(displayName.trim());
  if (!reference) return displayName;
  const resolved = resolve?.(displayName);
  const key = reference[1]
    .trim()
    .replace(/^['"]|['"]$/g, '')
    .replace(/:/g, '.');
  return resolved && resolved !== displayName && resolved !== key ? resolved : undefined;
}

// Resolves what to show for a consent element: its display name, else the default label of a system claim
// when claims is set, else the raw name. A permission name is never looked up as a claim. A resolver is
// needed only to show a display name that is a translation reference.
function useElementText(
  resolve: ResolveTemplate | undefined = undefined,
): (name: string, element?: LabeledElement, claims?: boolean) => ElementText {
  const {t} = useTranslation();
  return (name, element, claims = false) => {
    const description = element?.description;
    const displayName = element?.displayName ? resolveDisplayName(element.displayName, resolve) : undefined;
    if (displayName) return {label: displayName, description};
    const claim = claims && Object.hasOwn(SYSTEM_CLAIM_LABELS, name) ? SYSTEM_CLAIM_LABELS[name] : undefined;
    return {label: claim ? t(claim[0], claim[1]) : name, description};
  };
}

// The id that ties an element's description to its switch, so assistive technology reads the description
// with the control.
function getDescriptionId(kind: 'attribute' | 'permission', purposeId: string, name: string): string {
  return `consent-description-${kind}-${purposeId}-${name}`.replace(/\s/g, '_');
}

function isPermissionPurpose(purpose: ConsentPurpose): boolean {
  return purpose.type === 'permissions';
}

// The server sets permissionDelimiter on a permission purpose whose resource server declared its
// permissions hierarchical. The SDK's envelope predates the field, so it is read off an extension of
// the published type rather than added to it.
function getPermissionDelimiter(purpose: ConsentPurpose): string {
  return (purpose as ConsentPurpose & {permissionDelimiter?: string}).permissionDelimiter ?? '';
}

// Groups permission elements by rollup parent. Permissions whose `parent` is empty or whose
// parent is not itself a prompted permission appear under topLevel; the rest appear under their
// parent's entry in childrenOf.
function groupPermissionsByParent(permissions: ConsentPurpose['optional']): {
  topLevel: string[];
  childrenOf: Record<string, string[]>;
} {
  const names = new Set<string>(permissions.map((p) => p.name));
  const childrenOf: Record<string, string[]> = {};
  const topLevel: string[] = [];

  permissions.forEach((p) => {
    if (p.parent && names.has(p.parent)) {
      if (!childrenOf[p.parent]) {
        childrenOf[p.parent] = [];
      }
      childrenOf[p.parent].push(p.name);
    } else {
      topLevel.push(p.name);
    }
  });

  return {topLevel, childrenOf};
}

interface ConsentAdapterProps {
  consentData?: string | ConsentPurpose[] | {purposes: ConsentPurpose[]};
  formValues: Record<string, string>;
  onInputChange: (name: string, value: string) => void;
  /** Host of the client ID, shown with the redirect URI host when the server supplies both. */
  clientIdHost?: string;
  /** Host of the redirect URI the client returns to. */
  redirectUriHost?: string;
  /** Whether the redirect URI host is a loopback host, so the client runs on the user's device. */
  redirectUriLoopback?: boolean;
  /** Whether the user can choose how long their consent lasts. */
  promptValidityPeriod?: boolean;
  /** The longest validity period, in seconds, the user can choose. Absent when there is no limit. */
  maxValidityPeriod?: number;
  /** Resolves translation references, such as `{{t(key)}}`, in the display names the server sends. */
  resolve?: ResolveTemplate;
}

interface ClientHostsProps {
  clientIdHost: string;
  redirectUriHost: string;
  redirectUriLoopback: boolean;
}

// Shows where the client is published and where it returns to, and warns when it returns to the user's
// device, since any program on the device can use a loopback redirect URI.
function ClientHosts({clientIdHost, redirectUriHost, redirectUriLoopback}: ClientHostsProps): JSX.Element {
  const {t} = useTranslation();

  return (
    <Box className={cn('Flow--consentClient')} sx={{display: 'flex', flexDirection: 'column', gap: 1}}>
      <Typography
        className={cn('Text--body2')}
        variant="body2"
        sx={{color: 'text.secondary', minWidth: 0, overflowWrap: 'anywhere'}}
      >
        {t('consent:client.hosts', 'Published by {{clientIdHost}}. Returns to {{redirectUriHost}}.', {
          clientIdHost,
          redirectUriHost,
        })}
      </Typography>
      {redirectUriLoopback && (
        <Alert className={cn('Flow--consentDeviceWarning', 'Alert--root')} severity="warning">
          <Typography className={cn('Text--body2')} variant="body2">
            {t(
              'consent:client.deviceWarning',
              'This app runs on your device. Other programs on your device can use the same address, so continue only if you started this app.',
            )}
          </Typography>
        </Alert>
      )}
    </Box>
  );
}

// Optional permissions are opt-in: an absent form value means the user has not granted the permission. This
// must match how the SDK compiles consent_decisions on submit, or the screen and the token disagree.
function isPermissionChecked(formValues: Record<string, string>, purposeId: string, name: string): boolean {
  return formValues[getConsentOptionalKey(purposeId, name)] === 'true';
}

// collectDescendants returns the transitive set of descendants of `name` per the parent index.
function collectDescendants(name: string, childrenOf: Record<string, string[]>): string[] {
  const out: string[] = [];
  const direct = childrenOf[name] ?? [];
  direct.forEach((child) => {
    out.push(child);
    out.push(...collectDescendants(child, childrenOf));
  });
  return out;
}

function PermissionRow({
  purposeId,
  name,
  element = undefined,
  formValues,
  onInputChange,
  descendants,
  depth,
}: {
  purposeId: string;
  name: string;
  element?: LabeledElement;
  formValues: Record<string, string>;
  onInputChange: (key: string, value: string) => void;
  // Transitive descendants — used for parent-state rollup and cascade toggle.
  descendants: string[];
  depth: number;
}): JSX.Element {
  const elementText = useElementText();
  const {label, description} = elementText(name, element);
  const descriptionId = getDescriptionId('permission', purposeId, name);
  const selfChecked = isPermissionChecked(formValues, purposeId, name);
  const descendantsChecked = descendants.map((c) => isPermissionChecked(formValues, purposeId, c));
  const someDescendantsChecked = descendantsChecked.some(Boolean);
  const allDescendantsChecked = descendants.length > 0 && descendantsChecked.every(Boolean);
  const indeterminate = descendants.length > 0 && someDescendantsChecked && !allDescendantsChecked;
  const displayChecked = descendants.length > 0 ? allDescendantsChecked || selfChecked : selfChecked;

  const handleToggle = (checked: boolean): void => {
    onInputChange(getConsentOptionalKey(purposeId, name), checked ? 'true' : 'false');
    descendants.forEach((c) => {
      onInputChange(getConsentOptionalKey(purposeId, c), checked ? 'true' : 'false');
    });
  };

  return (
    <Box sx={{px: 1, pl: 1 + depth * 3}}>
      <FormControlLabel
        className={cn('FormControlLabel--root')}
        control={
          <Switch
            className={cn('Switch--root')}
            checked={displayChecked}
            onChange={(e): void => handleToggle((e.target as HTMLInputElement).checked)}
            size="small"
            slotProps={{
              input: {
                'aria-checked': indeterminate ? 'mixed' : displayChecked,
                'aria-describedby': description ? descriptionId : undefined,
              },
            }}
          />
        }
        label={
          <Box sx={{display: 'flex', alignItems: 'center', gap: 1.5}}>
            <Box
              sx={{
                width: 6,
                height: 6,
                borderRadius: '50%',
                backgroundColor: 'text.disabled',
                flexShrink: 0,
              }}
            />
            <Typography className={cn('Text--body2')} variant="body2" sx={{fontWeight: 500}}>
              {label}
            </Typography>
          </Box>
        }
        labelPlacement="start"
        sx={{
          m: 0,
          width: '100%',
          justifyContent: 'space-between',
          py: 0.5,
        }}
      />
      {description && (
        <FormHelperText id={descriptionId} sx={{mt: 0, mb: 0.5, ml: 3}}>
          {description}
        </FormHelperText>
      )}
      <Divider className={cn('Divider--root')} sx={{opacity: 0.5}} />
    </Box>
  );
}

// Expands or collapses long authorization detail content. With hiddenCount the collapsed label counts
// the items left out.
function DetailToggle({
  controls = undefined,
  expanded,
  hiddenCount = undefined,
  onToggle,
}: {
  controls?: string;
  expanded: boolean;
  hiddenCount?: number;
  onToggle: (expanded: boolean) => void;
}): JSX.Element {
  const {t} = useTranslation();
  let label = t('consent:authorizationDetails.showLess', 'Show less');
  if (!expanded) {
    label =
      hiddenCount === undefined
        ? t('consent:authorizationDetails.showMore', 'Show more')
        : t('consent:authorizationDetails.moreItems', {count: hiddenCount, defaultValue: '+{{count}} more'});
  }

  return (
    <Button
      className={cn('Button--root')}
      variant="text"
      size="small"
      aria-controls={controls}
      aria-expanded={expanded}
      onClick={(): void => onToggle(!expanded)}
      sx={{minWidth: 0, px: 0.5, py: 0, textTransform: 'none', fontSize: '0.8125rem', flexShrink: 0}}
    >
      {label}
    </Button>
  );
}

// Text from an authorization detail. It wraps anywhere, so a long unbroken token such as an IBAN or a URL
// never overflows, and text longer than its limit is clamped behind a toggle.
function DetailText({
  align = 'left',
  id = undefined,
  maxChars,
  maxLines,
  monospace = false,
  text,
  variant = 'body2',
}: {
  align?: 'left' | 'right';
  id?: string;
  maxChars: number;
  maxLines: number;
  monospace?: boolean;
  text: string;
  variant?: 'body2' | 'subtitle2';
}): JSX.Element {
  const [expanded, setExpanded] = useState(false);
  const long = isConsentDetailTextClamped(text, maxChars, maxLines);

  return (
    <Box
      sx={{
        display: 'flex',
        flexDirection: 'column',
        alignItems: align === 'right' ? 'flex-end' : 'flex-start',
        minWidth: 0,
        maxWidth: '100%',
      }}
    >
      <Typography
        id={id}
        className={cn(variant === 'subtitle2' ? 'Text--subtitle2' : 'Text--body2')}
        variant={variant}
        sx={{
          fontWeight: variant === 'subtitle2' ? 'bold' : 500,
          lineHeight: 1.45,
          maxWidth: '100%',
          overflowWrap: 'anywhere',
          textAlign: align,
          whiteSpace: monospace ? 'pre-wrap' : 'normal',
          ...(monospace && {
            width: '100%',
            boxSizing: 'border-box',
            fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
            fontSize: '0.75rem',
            fontWeight: 400,
            px: 1,
            py: 0.75,
            border: 1,
            borderColor: 'divider',
            borderRadius: 1,
            backgroundColor: 'action.hover',
          }),
          ...(long &&
            !expanded && {
              display: '-webkit-box',
              overflow: 'hidden',
              WebkitBoxOrient: 'vertical',
              WebkitLineClamp: maxLines,
            }),
        }}
      >
        {text}
      </Typography>
      {long && <DetailToggle controls={id} expanded={expanded} onToggle={setExpanded} />}
    </Box>
  );
}

// A chip keeps to one line; a long item is cut short with an ellipsis and shown in full on hover.
const CHIP_SX = {maxWidth: '100%', minWidth: 0};

export interface AuthorizationDetailValueProps {
  // Side the value is aligned to: end beside its label, start when stacked below it. Defaults to end.
  align?: 'start' | 'end';
  purposeId: string;
  detailId: string;
  row: ConsentDetailRow;
  formValues: Record<string, string>;
  onInputChange: (key: string, value: string) => void;
}

// One field of an authorization detail. A field the user may modify before approving is editable; the
// SDK's useConsentDetailField holds its state, checks what is typed against the value that was shown,
// and writes the decision, so this only draws it. The server checks whatever is submitted. Exported so an
// editor of a type can show a field exactly as the consent screen does.
export function AuthorizationDetailValue({
  align = 'end',
  purposeId,
  detailId,
  row,
  formValues,
  onInputChange,
}: AuthorizationDetailValueProps): JSX.Element {
  const detailText = useDetailText();
  const field = useConsentDetailField({purposeId, detailId, row, formValues, onInputChange, t: detailText});
  const {inputId, label, listDisplay} = field;
  const collapse = (items: ReactNode[]): ReactNode[] => items.slice(0, listDisplay.visibleCount);
  const listToggle = listDisplay.isCollapsible && (
    <DetailToggle
      expanded={field.isListExpanded}
      hiddenCount={listDisplay.hiddenCount}
      onToggle={field.handleListToggle}
    />
  );
  const groupSx = {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: align === 'end' ? 'flex-end' : 'flex-start',
    gap: 0.75,
    minWidth: 0,
    maxWidth: '100%',
    // Stacked below its label, the list takes the row's width and wraps within it; a chip's one-line label
    // must not widen the screen it sits in.
    ...(align === 'start' && {width: '100%', contain: 'inline-size'}),
  };

  if (field.kind === 'number' || field.kind === 'date') {
    return (
      <TextField
        id={inputId}
        className={cn('TextField--root')}
        type={field.kind}
        size="small"
        value={field.text}
        error={Boolean(field.error)}
        helperText={field.error?.message}
        onChange={(e: ChangeEvent<HTMLInputElement>): void => field.handleChange(e.target.value)}
        onBlur={field.handleBlur}
        slotProps={{
          htmlInput: {
            'aria-label': label,
            // The description, and the error once there is one, describe the input. Passing the attribute
            // replaces the one the text field sets for its error, so both are named here.
            'aria-describedby':
              [field.descriptionId, field.error && `${inputId}-helper-text`].filter(Boolean).join(' ') || undefined,
            ...(field.kind === 'number' && {step: field.step ?? 'any'}),
            max: field.max,
            min: field.min,
          },
        }}
        sx={field.kind === 'number' ? {maxWidth: 140} : undefined}
      />
    );
  }

  if (field.kind === 'removeItems') {
    return (
      <Box role="group" aria-label={label} aria-describedby={field.descriptionId} sx={groupSx}>
        {collapse(
          field.items.map(({selected, toggleable, value}, index) => {
            const toggle = toggleable ? (): void => field.handleToggle(value) : undefined;
            // The whole chip toggles the item: a kept item is removed while more than the fewest the field
            // must keep remain, and never the last one, since to grant none of them the user declines the
            // detail instead. A removed item stays visible so the user can add it back.
            return (
              <Chip
                key={String(value)}
                id={`${inputId}_${index}`}
                className={cn('Chip--root')}
                size="small"
                label={String(value)}
                title={String(value)}
                color={selected ? 'primary' : 'default'}
                variant="outlined"
                aria-pressed={toggleable ? selected : undefined}
                aria-label={
                  toggleable
                    ? detailText(
                        selected
                          ? 'consent.authorization_details.remove_item'
                          : 'consent.authorization_details.add_back_item',
                        {item: String(value)},
                        selected ? '{{item}}, remove' : '{{item}}, add back',
                      )
                    : undefined
                }
                onClick={toggle}
                onDelete={selected ? toggle : undefined}
                sx={
                  selected
                    ? CHIP_SX
                    : {
                        ...CHIP_SX,
                        '&&': {
                          backgroundColor: 'transparent',
                          borderColor: 'divider',
                          color: 'text.disabled',
                          textDecoration: 'line-through',
                        },
                      }
                }
              />
            );
          }),
        )}
        {listToggle}
      </Box>
    );
  }

  if (field.kind === 'addItems') {
    // The items shown cannot be removed, since removing one would grant more. Items the user adds can be
    // taken out again before approving, and the values the type allows are offered to add.
    return (
      <Box role="group" aria-label={label} aria-describedby={field.descriptionId} sx={groupSx}>
        {collapse(
          field.items.map(({origin, toggleable, value}, index) => {
            if (origin === 'shown') {
              return (
                <Chip
                  key={String(value)}
                  id={`${inputId}_${index}`}
                  className={cn('Chip--root')}
                  size="small"
                  color="primary"
                  variant="outlined"
                  label={String(value)}
                  title={String(value)}
                  sx={CHIP_SX}
                />
              );
            }
            const toggle = (): void => field.handleToggle(value);
            if (origin === 'added') {
              return (
                <Chip
                  key={`added-${String(value)}`}
                  id={`${inputId}_added_${String(value)}`}
                  className={cn('Chip--root')}
                  size="small"
                  color="primary"
                  variant="outlined"
                  label={String(value)}
                  title={String(value)}
                  aria-label={detailText(
                    'consent.authorization_details.remove_item',
                    {item: String(value)},
                    '{{item}}, remove',
                  )}
                  onClick={toggle}
                  onDelete={toggle}
                  sx={CHIP_SX}
                />
              );
            }
            // An offered value cannot be added once the list holds the most items its type allows.
            return (
              <Chip
                key={`offered-${String(value)}`}
                id={`${inputId}_offered_${String(value)}`}
                className={cn('Chip--root')}
                size="small"
                variant="outlined"
                label={`+ ${String(value)}`}
                title={String(value)}
                aria-label={detailText(
                  'consent.authorization_details.add_item',
                  {item: String(value)},
                  '{{item}}, add',
                )}
                disabled={!toggleable}
                onClick={toggleable ? toggle : undefined}
                sx={{...CHIP_SX, '&&': {borderStyle: 'dashed', borderColor: 'divider', color: 'text.secondary'}}}
              />
            );
          }),
        )}
        {listToggle}
        {field.isTypedItemAllowed && (
          <TextField
            id={`${inputId}_new`}
            className={cn('TextField--root')}
            size="small"
            value={field.text}
            onChange={(e: ChangeEvent<HTMLInputElement>): void => field.handleChange(e.target.value)}
            onKeyDown={(e: KeyboardEvent<HTMLInputElement>): void => {
              if (e.key === 'Enter') {
                e.preventDefault();
                field.handleAdd((e.target as HTMLInputElement).value);
              }
            }}
            slotProps={{
              htmlInput: {
                'aria-label': detailText('consent.authorization_details.new_item', {label}, '{{label}}, add'),
                'aria-describedby': field.descriptionId,
              },
            }}
            sx={{maxWidth: 140}}
          />
        )}
      </Box>
    );
  }

  const textAlign = align === 'end' ? 'right' : 'left';

  // A long list of plain values shows its first items, the rest behind a toggle.
  if (field.isPlainList && listDisplay.isCollapsible) {
    return (
      <Box sx={{...groupSx, alignItems: 'baseline', gap: '2px 6px'}}>
        <DetailText
          align={textAlign}
          maxChars={Number.POSITIVE_INFINITY}
          maxLines={Number.POSITIVE_INFINITY}
          text={formatConsentDetailValue((row.value as unknown[]).slice(0, listDisplay.visibleCount))}
        />
        {listToggle}
      </Box>
    );
  }

  // Structured JSON reads as an indented block rather than one long line.
  if (isConsentDetailStructured(row.value)) {
    return (
      <DetailText
        monospace
        maxChars={Number.POSITIVE_INFINITY}
        maxLines={CONSENT_DETAIL_DISPLAY_LIMITS.structuredLines}
        text={formatConsentDetailValue(row.value, 2)}
      />
    );
  }

  return (
    <DetailText
      align={textAlign}
      maxChars={CONSENT_DETAIL_DISPLAY_LIMITS.valueChars}
      maxLines={CONSENT_DETAIL_DISPLAY_LIMITS.valueLines}
      text={formatConsentDetailValue(row.value)}
    />
  );
}

// The heading of an authorization detail, clamped as long text is. Exported so an editor of a type can
// show the heading exactly as the consent screen does.
export function AuthorizationDetailSummary({id = undefined, text}: {id?: string; text: string}): JSX.Element {
  return (
    <DetailText
      id={id}
      variant="subtitle2"
      maxChars={CONSENT_DETAIL_DISPLAY_LIMITS.summaryChars}
      maxLines={CONSENT_DETAIL_DISPLAY_LIMITS.summaryLines}
      text={text}
    />
  );
}

function AuthorizationDetailCard({
  purposeId,
  element,
  formValues,
  onInputChange,
}: {
  purposeId: string;
  element: ConsentElement;
  formValues: Record<string, string>;
  onInputChange: (key: string, value: string) => void;
}): JSX.Element {
  const {t} = useTranslation();
  const detailId = element.name;
  const summaryId = `consent_authz_detail_${purposeId}_${detailId}_summary`;

  return (
    <ConsentAuthorizationDetail
      purposeId={purposeId}
      element={element}
      formValues={formValues}
      onInputChange={onInputChange}
    >
      {({handleChange, isApproved, rows, summary}) => (
        <Box
          className={cn('Flow--consent-authorization-detail')}
          sx={{border: 1, borderColor: 'divider', borderRadius: 1, p: 1.5, mt: 1}}
        >
          <Box sx={{mb: 1}}>
            <AuthorizationDetailSummary id={summaryId} text={summary} />
          </Box>
          {rows.length > 0 && (
            <Box sx={{display: 'flex', flexDirection: 'column', mb: 1}}>
              {rows.map((row, rowIdx) => {
                const layout = getAuthorizationDetailRowLayout(row);
                return (
                  <Box key={row.path ?? rowIdx} sx={layout.row}>
                    <Box sx={{...layout.label, display: 'flex', flexDirection: 'column'}}>
                      <Typography
                        className={cn('Text--body2')}
                        variant="body2"
                        sx={{color: 'text.secondary', lineHeight: 'inherit'}}
                      >
                        {row.label || row.path}
                      </Typography>
                      {row.description && (
                        <Typography
                          id={getConsentDetailDescriptionId(purposeId, detailId, row.path)}
                          className={cn('Text--caption', 'Flow--consent-detail-description')}
                          variant="caption"
                          sx={{color: 'text.secondary', lineHeight: 1.4}}
                        >
                          {row.description}
                        </Typography>
                      )}
                    </Box>
                    <Box sx={layout.value}>
                      <AuthorizationDetailValue
                        align={layout.stacked ? 'start' : 'end'}
                        purposeId={purposeId}
                        detailId={detailId}
                        row={row}
                        formValues={formValues}
                        onInputChange={onInputChange}
                      />
                    </Box>
                  </Box>
                );
              })}
            </Box>
          )}
          <Box sx={{px: 1}}>
            <Divider className={cn('Divider--root')} sx={{opacity: 0.5}} />
            <FormControlLabel
              className={cn('FormControlLabel--root')}
              control={
                <Switch
                  className={cn('Switch--root')}
                  checked={isApproved}
                  slotProps={{input: {id: `consent_opt_${purposeId}_${detailId}`, 'aria-describedby': summaryId}}}
                  onChange={(e): void => handleChange((e.target as HTMLInputElement).checked)}
                  size="small"
                />
              }
              label={
                <Typography className={cn('Text--body2')} variant="body2" sx={{fontWeight: 500}}>
                  {t('consent:authorizationDetails.approve', 'Approve')}
                </Typography>
              }
              labelPlacement="start"
              sx={{m: 0, width: '100%', justifyContent: 'space-between', py: 0.5}}
            />
          </Box>
        </Box>
      )}
    </ConsentAuthorizationDetail>
  );
}

// PermissionBranch renders one root switch with read-only descendants.
// A root grant cannot represent child exceptions.
function PermissionBranch({
  purposeId,
  name,
  elements,
  childrenOf,
  decisionDescendants,
  formValues,
  onInputChange,
}: {
  purposeId: string;
  name: string;
  elements: ConsentPurpose['optional'];
  childrenOf: Record<string, string[]>;
  decisionDescendants: string[];
  formValues: Record<string, string>;
  onInputChange: (key: string, value: string) => void;
}): JSX.Element {
  const elementText = useElementText();
  const {label, description} = elementText(name, findElement(name, elements));
  const descriptionId = getDescriptionId('permission', purposeId, name);
  const descendants = collectDescendants(name, childrenOf);
  const checked = isPermissionChecked(formValues, purposeId, name);

  const handleToggle = (next: boolean): void => {
    onInputChange(getConsentOptionalKey(purposeId, name), next ? 'true' : 'false');
    decisionDescendants.forEach((descendant) => {
      onInputChange(getConsentOptionalKey(purposeId, descendant), next ? 'true' : 'false');
    });
  };

  const renderNode = (child: string): JSX.Element => {
    const childText = elementText(child, findElement(child, elements));
    return (
      <TreeView.TreeItem
        key={child}
        itemId={`${name}/${child}`}
        label={
          <Box>
            <Typography className={cn('Text--body2')} variant="body2" sx={{fontWeight: 500}}>
              {childText.label}
            </Typography>
            {childText.description && <FormHelperText sx={{mt: 0}}>{childText.description}</FormHelperText>}
          </Box>
        }
      >
        {(childrenOf[child] ?? []).map(renderNode)}
      </TreeView.TreeItem>
    );
  };

  return (
    <Box sx={{px: 1}}>
      <FormControlLabel
        className={cn('FormControlLabel--root')}
        control={
          <Switch
            className={cn('Switch--root')}
            checked={checked}
            onChange={(e): void => handleToggle((e.target as HTMLInputElement).checked)}
            size="small"
            slotProps={{input: {'aria-describedby': description ? descriptionId : undefined}}}
          />
        }
        label={
          <Typography className={cn('Text--body2')} variant="body2" sx={{fontWeight: 500}}>
            {label}
          </Typography>
        }
        labelPlacement="start"
        sx={{m: 0, width: '100%', justifyContent: 'space-between', py: 0.5}}
      />
      {description && (
        <FormHelperText id={descriptionId} sx={{mt: 0, mb: 0.5}}>
          {description}
        </FormHelperText>
      )}
      {descendants.length > 0 && (
        <TreeView.SimpleTreeView disableSelection aria-label={label}>
          {(childrenOf[name] ?? []).map(renderNode)}
        </TreeView.SimpleTreeView>
      )}
      <Divider className={cn('Divider--root')} sx={{opacity: 0.5}} />
    </Box>
  );
}

interface ValidityPeriodInputProps {
  value: string;
  maxValidityPeriod?: number;
  onChange: (value: string) => void;
  onOneTimeChange: (oneTime: boolean) => void;
}

const VALIDITY_TEXT: Record<ConsentValidityTextKey, [key: string, fallback: string]> = {
  custom_label: ['consent:validity.customLabel', 'Custom validity'],
  custom_unit_label: ['consent:validity.customUnitLabel', 'Unit'],
  hint_custom: ['consent:validity.hintCustom', 'Enter a whole number.'],
  hint_custom_max: ['consent:validity.hintCustomMax', 'Enter a whole number, up to {{max}}.'],
  hint_expires: ['consent:validity.hintExpires', 'Your consent expires in {{duration}}.'],
  hint_never: [
    'consent:validity.hintNever',
    'You will not be asked again unless this application asks for more access.',
  ],
  hint_once: ['consent:validity.hintOnce', 'You will be asked again the next time you sign in.'],
  option_custom: ['consent:validity.optionCustom', 'Custom'],
  option_never: ['consent:validity.optionNever', 'No expiry'],
};

const DIGITS_ONLY = /^\d*$/;

// Returns the text of the validity field after an edit, or undefined to keep the current text. The field shows a
// period name such as "1 hour" or the digits of a typed number of seconds. Over a name, deleting clears the field,
// typing a digit starts a number, and anything else is refused.
function editValidityText(shown: string, next: string, event: SyntheticEvent): string | undefined {
  if (DIGITS_ONLY.test(shown)) return next.replace(/\D/g, '');
  if (DIGITS_ONLY.test(next)) return next;

  const {data, inputType} = event.nativeEvent as Partial<InputEvent>;
  if (inputType?.startsWith('delete')) return '';
  if (typeof data === 'string' && data !== '' && DIGITS_ONLY.test(data)) return data;

  return undefined;
}

// Lets the user decide whether the decision is remembered. Ticked, the user picks a period that fits the limit or
// types a number of seconds. Unticked, the user is asked again at the next sign-in. The shortest period is put in the
// form when the field starts, so what the user sees is what is submitted. Nothing is shown when there is no choice.
function ValidityPeriodInput({
  value,
  maxValidityPeriod = undefined,
  onChange,
  onOneTimeChange,
}: ValidityPeriodInputProps): JSX.Element | null {
  const {t, i18n} = useTranslation();
  const [remembering, setRemembering] = useState<boolean>(
    () => getConsentValidityChoices(maxValidityPeriod, value).remember,
  );
  const {initial, once, remember, remembered, selected}: ConsentValidityChoices = getConsentValidityChoices(
    maxValidityPeriod,
    value,
    remembering,
  );
  const translate = (key: ConsentValidityTextKey, params?: Record<string, string>): string =>
    t(VALIDITY_TEXT[key][0], VALIDITY_TEXT[key][1], params);
  const periodLabel: string = t('consent:validity.label', 'Ask me again');
  const textOf = (option: ConsentValidityOption): ConsentValidityOptionText =>
    getConsentValidityOptionText(option, translate, i18n.language);
  const units: ConsentValidityUnit[] = getConsentValidityCustomUnits(maxValidityPeriod);
  const prefilled: {amount: string; unit: ConsentValidityUnit} | undefined =
    !selected && Number.isFinite(Number(value)) ? splitConsentValidityPeriod(Number(value), units) : undefined;
  const [text, setText] = useState<string>(() => (selected ? textOf(selected).label : (prefilled?.amount ?? value)));
  const [unitOpen, setUnitOpen] = useState<boolean>(false);
  const [unit, setUnit] = useState<ConsentValidityUnit>(
    () => prefilled?.unit ?? (units.includes('minute') ? 'minute' : 'second'),
  );

  useEffect(() => {
    if (once && value === '') onChange(initial.value);
  }, [initial.value, once, onChange, value]);

  if (!once) return null;

  const typing: boolean = remember && DIGITS_ONLY.test(text);
  const maxAmount: number | undefined = getConsentValidityCustomMax(maxValidityPeriod, unit);
  let hintText: string = textOf(selected ?? once).hint;
  if (typing) {
    hintText =
      maxAmount === undefined ? translate('hint_custom') : translate('hint_custom_max', {max: String(maxAmount)});
  }

  // When focus leaves the field and the unit select, a typed number that is one of the periods shows as its name.
  const settleText = (event: FocusEvent<HTMLElement>): void => {
    if (unitOpen || event.currentTarget.contains(event.relatedTarget as Node | null)) return;
    if (selected) setText(textOf(selected).label);
  };

  const applyCustom = (digits: string, nextUnit: ConsentValidityUnit): void => {
    const period: ConsentValidityCustomPeriod = getConsentValidityCustomPeriod(digits, maxValidityPeriod, nextUnit);
    setUnit(nextUnit);
    setText(period.amount === '' ? digits : period.amount);
    onChange(period.seconds === '' ? initial.value : period.seconds);
  };
  const hint: ReactNode = (
    <FormHelperText id="consent-validity-period-hint" sx={{m: 0}}>
      {hintText}
    </FormHelperText>
  );

  return (
    <Box className={cn('Flow--consentValidity')} sx={{display: 'flex', flexDirection: 'column', gap: 2}}>
      <FormControlLabel
        control={
          <Checkbox
            size="small"
            id="consent-validity-remember"
            checked={remember}
            onChange={(e) => {
              setRemembering(e.target.checked);
              setText(textOf(initial).label);
              onOneTimeChange(!e.target.checked);
              onChange(e.target.checked ? initial.value : once.value);
            }}
          />
        }
        label={t('consent:validity.remember', 'Remember my decision')}
      />
      {remember ? (
        <FormControl fullWidth className={cn('FormControl--root')} sx={{gap: 1.5}}>
          <Box sx={{display: 'flex', alignItems: 'flex-start', gap: 1.5}} onBlur={settleText}>
            <Box sx={{flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column'}}>
              <FormLabel htmlFor="consent-validity-period" className={cn('Label--root')}>
                {periodLabel}
              </FormLabel>
              <Autocomplete<ConsentValidityOption, false, true, true>
                freeSolo
                forcePopupIcon
                disableClearable
                selectOnFocus
                fullWidth
                size="small"
                className={cn('Autocomplete--root')}
                id="consent-validity-period"
                options={remembered}
                filterOptions={(options: ConsentValidityOption[]) => options}
                value={selected ?? value}
                inputValue={text}
                getOptionLabel={(option: ConsentValidityOption | string) =>
                  typeof option === 'string' ? option : textOf(option).label
                }
                isOptionEqualToValue={(option: ConsentValidityOption, current: ConsentValidityOption | string) =>
                  typeof current === 'string' ? textOf(option).label === current : option.id === current.id
                }
                onInputChange={(event, next: string, reason) => {
                  if (reason !== 'input') return;
                  const digits: string | undefined = editValidityText(text, next, event);
                  if (digits === undefined) return;
                  applyCustom(digits, unit);
                }}
                onChange={(_event, picked: ConsentValidityOption | string) => {
                  if (typeof picked === 'string') return;
                  setText(textOf(picked).label);
                  onChange(picked.value);
                }}
                renderInput={(params) => (
                  <TextField
                    {...params}
                    size="small"
                    slotProps={{
                      ...params.slotProps,

                      htmlInput: {
                        ...params.slotProps.htmlInput,
                        'aria-label': periodLabel,
                        'aria-describedby': 'consent-validity-period-hint',
                        inputMode: 'numeric',
                      },
                    }}
                  />
                )}
              />
            </Box>
            {typing && (
              <Box sx={{display: 'flex', flexDirection: 'column'}}>
                <FormLabel htmlFor="consent-validity-unit" className={cn('Label--root')}>
                  {translate('custom_unit_label')}
                </FormLabel>
                <Select
                  size="small"
                  id="consent-validity-unit"
                  value={unit}
                  onOpen={() => setUnitOpen(true)}
                  onClose={() => setUnitOpen(false)}
                  onChange={(e) =>
                    applyCustom(DIGITS_ONLY.test(text) ? text : '', e.target.value as ConsentValidityUnit)
                  }
                  SelectDisplayProps={{'aria-label': translate('custom_unit_label')}}
                  sx={{minWidth: 120}}
                >
                  {units.map((option: ConsentValidityUnit) => (
                    <MenuItem key={option} value={option}>
                      {getConsentValidityUnitLabel(option, i18n.language)}
                    </MenuItem>
                  ))}
                </Select>
              </Box>
            )}
          </Box>
          {hint}
        </FormControl>
      ) : (
        hint
      )}
    </Box>
  );
}

export default function ConsentAdapter({
  consentData = undefined,
  formValues,
  onInputChange,
  clientIdHost = undefined,
  redirectUriHost = undefined,
  redirectUriLoopback = false,
  promptValidityPeriod = false,
  maxValidityPeriod = undefined,
  resolve = undefined,
}: ConsentAdapterProps): JSX.Element | null {
  const {t} = useTranslation();
  const elementText = useElementText(resolve);
  const attributeText = (purpose: ConsentPurpose, attr: string): ElementText =>
    elementText(attr, findElement(attr, purpose.essential, purpose.optional), true);
  if (!consentData) return null;

  return (
    <Consent consentData={consentData} formValues={formValues} onInputChange={onInputChange}>
      {({purposes}: ConsentRenderProps) => (
        <Box className={cn('Flow--consent')} sx={{display: 'flex', flexDirection: 'column', gap: 2, mt: 1}}>
          {clientIdHost && redirectUriHost && (
            <ClientHosts
              clientIdHost={clientIdHost}
              redirectUriHost={redirectUriHost}
              redirectUriLoopback={redirectUriLoopback}
            />
          )}
          {purposes.map((purpose, idx) => (
            <Box key={purpose.purposeId ?? idx}>
              {isAuthorizationDetailPurpose(purpose) &&
                (purpose.optional ?? []).map((element) => (
                  <AuthorizationDetailCard
                    key={element.name}
                    purposeId={purpose.purposeId}
                    element={element}
                    formValues={formValues}
                    onInputChange={onInputChange}
                  />
                ))}
              {isPermissionPurpose(purpose) && purpose.optional && purpose.optional.length > 0 && (
                <Box sx={{mt: 1}}>
                  <Typography className={cn('Text--subtitle2')} variant="subtitle2" sx={{fontWeight: 'bold', mb: 0.5}}>
                    {t('consent:permissions.title', 'Permissions')}
                  </Typography>
                  {(() => {
                    const delimiter = getPermissionDelimiter(purpose);
                    const grouped = groupPermissionsByParent(purpose.optional);
                    if (delimiter) {
                      const displayElements =
                        (purpose as ConsentPurpose & {displayElements?: ConsentPurpose['optional']}).displayElements ??
                        purpose.optional;
                      const displayTree = groupPermissionsByParent(displayElements);
                      return (
                        <>
                          <Typography className={cn('Text--body2')} variant="body2" sx={{mb: 1}}>
                            {t('consent:permissions.reviewPermissions', 'Review the permissions being requested')}
                          </Typography>
                          <Box sx={{display: 'flex', flexDirection: 'column'}}>
                            {grouped.topLevel.map((name) => (
                              <PermissionBranch
                                key={name}
                                purposeId={purpose.purposeId}
                                name={name}
                                elements={[...purpose.optional, ...displayElements]}
                                childrenOf={displayTree.childrenOf}
                                decisionDescendants={collectDescendants(name, grouped.childrenOf)}
                                formValues={formValues}
                                onInputChange={onInputChange}
                              />
                            ))}
                          </Box>
                          <Alert
                            className={cn('Flow--consentHierarchyNotice', 'Alert--root')}
                            severity="info"
                            sx={{mt: 1}}
                          >
                            <Typography className={cn('Text--body2')} variant="body2">
                              {t(
                                'consent:permissions.subtreeNotice',
                                'Granting a resource includes current and future permissions beneath it.',
                              )}
                            </Typography>
                          </Alert>
                        </>
                      );
                    }
                    const renderNode = (name: string, depth: number): JSX.Element => {
                      const direct = grouped.childrenOf[name] ?? [];
                      const descendants = collectDescendants(name, grouped.childrenOf);
                      return (
                        <Box key={name}>
                          <PermissionRow
                            purposeId={purpose.purposeId}
                            name={name}
                            element={findElement(name, purpose.optional)}
                            formValues={formValues}
                            onInputChange={onInputChange}
                            descendants={descendants}
                            depth={depth}
                          />
                          {direct.map((childName) => renderNode(childName, depth + 1))}
                        </Box>
                      );
                    };
                    return (
                      <Box sx={{display: 'flex', flexDirection: 'column'}}>
                        {grouped.topLevel.map((name) => renderNode(name, 0))}
                      </Box>
                    );
                  })()}
                </Box>
              )}
              {!isAuthorizationDetailPurpose(purpose) &&
                !isPermissionPurpose(purpose) &&
                purpose.essential &&
                purpose.essential.length > 0 && (
                  <Box sx={{mt: 1}}>
                    <Typography
                      className={cn('Text--subtitle2')}
                      variant="subtitle2"
                      sx={{fontWeight: 'bold', mb: 0.5}}
                    >
                      Essential Attributes
                    </Typography>
                    <ConsentCheckboxList
                      variant="ESSENTIAL"
                      purpose={purpose}
                      formValues={formValues}
                      onInputChange={onInputChange}
                    >
                      {({attributes, isChecked}) => (
                        <Box sx={{display: 'flex', flexDirection: 'column'}}>
                          {attributes.map((attr) => (
                            <Box key={attr} sx={{px: 1}}>
                              <FormControlLabel
                                className={cn('FormControlLabel--root')}
                                control={
                                  <Switch
                                    className={cn('Switch--root')}
                                    checked={isChecked(attr)}
                                    disabled
                                    size="small"
                                    slotProps={{
                                      input: {
                                        'aria-describedby': attributeText(purpose, attr).description
                                          ? getDescriptionId('attribute', purpose.purposeId, attr)
                                          : undefined,
                                      },
                                    }}
                                  />
                                }
                                label={
                                  <Box sx={{display: 'flex', alignItems: 'center', gap: 1.5}}>
                                    <Box
                                      sx={{
                                        width: 6,
                                        height: 6,
                                        borderRadius: '50%',
                                        backgroundColor: 'text.disabled',
                                        flexShrink: 0,
                                      }}
                                    />
                                    <Typography className={cn('Text--body2')} variant="body2" sx={{fontWeight: 500}}>
                                      {attributeText(purpose, attr).label}
                                    </Typography>
                                  </Box>
                                }
                                labelPlacement="start"
                                sx={{
                                  m: 0,
                                  width: '100%',
                                  justifyContent: 'space-between',
                                  py: 0.5,
                                }}
                              />
                              {attributeText(purpose, attr).description && (
                                <FormHelperText
                                  id={getDescriptionId('attribute', purpose.purposeId, attr)}
                                  sx={{mt: 0, mb: 0.5, ml: 3}}
                                >
                                  {attributeText(purpose, attr).description}
                                </FormHelperText>
                              )}
                              <Divider className={cn('Divider--root')} sx={{opacity: 0.5}} />
                            </Box>
                          ))}
                        </Box>
                      )}
                    </ConsentCheckboxList>
                  </Box>
                )}
              {!isAuthorizationDetailPurpose(purpose) &&
                !isPermissionPurpose(purpose) &&
                purpose.optional &&
                purpose.optional.length > 0 && (
                  <Box sx={{mt: 1}}>
                    <Typography
                      className={cn('Text--subtitle2')}
                      variant="subtitle2"
                      sx={{fontWeight: 'bold', mb: 0.5}}
                    >
                      Optional Attributes
                    </Typography>
                    <ConsentCheckboxList
                      variant="OPTIONAL"
                      purpose={purpose}
                      formValues={formValues}
                      onInputChange={onInputChange}
                    >
                      {({attributes, isChecked, handleChange}) => (
                        <Box sx={{display: 'flex', flexDirection: 'column'}}>
                          {attributes.map((attr) => (
                            <Box key={attr} sx={{px: 1}}>
                              <FormControlLabel
                                className={cn('FormControlLabel--root')}
                                control={
                                  <Switch
                                    className={cn('Switch--root')}
                                    checked={isChecked(attr)}
                                    onChange={(e) => handleChange(attr, (e.target as HTMLInputElement).checked)}
                                    size="small"
                                    slotProps={{
                                      input: {
                                        'aria-describedby': attributeText(purpose, attr).description
                                          ? getDescriptionId('attribute', purpose.purposeId, attr)
                                          : undefined,
                                      },
                                    }}
                                  />
                                }
                                label={
                                  <Box sx={{display: 'flex', alignItems: 'center', gap: 1.5}}>
                                    <Box
                                      sx={{
                                        width: 6,
                                        height: 6,
                                        borderRadius: '50%',
                                        backgroundColor: 'text.disabled',
                                        flexShrink: 0,
                                      }}
                                    />
                                    <Typography className={cn('Text--body2')} variant="body2" sx={{fontWeight: 500}}>
                                      {attributeText(purpose, attr).label}
                                    </Typography>
                                  </Box>
                                }
                                labelPlacement="start"
                                sx={{
                                  m: 0,
                                  width: '100%',
                                  justifyContent: 'space-between',
                                  py: 0.5,
                                }}
                              />
                              {attributeText(purpose, attr).description && (
                                <FormHelperText
                                  id={getDescriptionId('attribute', purpose.purposeId, attr)}
                                  sx={{mt: 0, mb: 0.5, ml: 3}}
                                >
                                  {attributeText(purpose, attr).description}
                                </FormHelperText>
                              )}
                              <Divider className={cn('Divider--root')} sx={{opacity: 0.5}} />
                            </Box>
                          ))}
                        </Box>
                      )}
                    </ConsentCheckboxList>
                  </Box>
                )}
              {idx < purposes.length - 1 && <Divider className={cn('Divider--root')} sx={{mt: 2}} />}
            </Box>
          ))}
          {promptValidityPeriod && (
            <ValidityPeriodInput
              value={formValues[CONSENT_VALIDITY_PERIOD_KEY] ?? ''}
              maxValidityPeriod={maxValidityPeriod}
              onChange={(value) => onInputChange(CONSENT_VALIDITY_PERIOD_KEY, value)}
              onOneTimeChange={(oneTime) => onInputChange(CONSENT_ONE_TIME_KEY, String(oneTime))}
            />
          )}
        </Box>
      )}
    </Consent>
  );
}
