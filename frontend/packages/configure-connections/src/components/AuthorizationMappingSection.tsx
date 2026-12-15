// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ReadOnlyFieldset, SettingsCard} from '@thunderid/components';
import {
  PermissionCatalog,
  removePermissions,
  useGetResourceServers,
  type ResourcePermissions,
} from '@thunderid/configure-resource-servers';
import {
  Autocomplete,
  Box,
  Button,
  Chip,
  FormControl,
  FormLabel,
  IconButton,
  MenuItem,
  Select,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {Plus, Trash2} from '@wso2/oxygen-ui-icons-react';
import {createContext, type JSX, useContext, useMemo, useState} from 'react';
import {useTranslation} from 'react-i18next';
import DelimiterField from './DelimiterField';
import useGetGroupsForMapping from '../api/useGetGroupsForMapping';
import useGetRolesForMapping from '../api/useGetRolesForMapping';
import type {
  AuthorizationDirectMapping,
  AuthorizationOperator,
  AuthorizationRuleMapping,
  AuthorizationTargetType,
  AuthorizationValueType,
} from '../models/connection';
import {
  defaultOperatorFor,
  fromAuthorizationMappings,
  type KeyedAuthorizationMapping,
  type KeyedAuthorizationValue,
  mappingIsAttempted,
  mappingIsComplete,
  newAuthorizationMapping,
  newValueRow,
  operatorsFor,
  ruleRowAttempted,
  ruleRowIsComplete,
  toAuthorizationMappings,
} from '../utils/authorizationMapping';

export interface AuthorizationMappingSectionProps {
  /** The organization unit of the connection. Rules can grant only the roles it owns or has shared with it, and the
   * groups it owns. */
  ouId?: string;
  initialRuleConfig?: AuthorizationRuleMapping[];
  initialDirectConfig?: AuthorizationDirectMapping[];
  onRuleChange: (mappings: AuthorizationRuleMapping[] | undefined, valid: boolean) => void;
  onDirectChange: (mappings: AuthorizationDirectMapping[] | undefined, valid: boolean) => void;
  /** Replaces the default card description. */
  description?: string;
  /** Locks every control while keeping the permission tree expandable, so it can still be read. */
  readOnly?: boolean;
}

/** Whether the section is shown to an admin who may not change it. */
const LockedContext = createContext(false);

const VALUE_TYPES: AuthorizationValueType[] = ['string', 'number', 'boolean', 'array'];
const TARGET_TYPES: AuthorizationTargetType[] = ['role', 'group', 'permission'];

// No search endpoint exists yet for roles, groups, or resource servers, so each picker fetches one
// page and filters client-side. 100 is the server's enforced maximum page size, not a UI choice.
const PICKER_PAGE_SIZE = 100;

interface PickerOption {
  id: string;
  name: string;
  unavailable?: boolean;
}

/**
 * Resolves stored target ids to picker entries. An id missing from the complete list is one the organization unit can
 * no longer grant, such as a role no longer shared with it, so it is marked unavailable for the admin to remove. An id
 * missing from a partial list (beyond PICKER_PAGE_SIZE, or still loading) keeps a plain entry, or the next onChange,
 * which reports only what Autocomplete rendered, would silently drop it.
 */
function resolveSelected(
  value: string[],
  options: PickerOption[],
  listComplete: boolean,
  unavailableLabel: (id: string) => string,
): PickerOption[] {
  return value.map(
    (id) =>
      options.find((o) => o.id === id) ??
      (listComplete ? {id, name: unavailableLabel(id), unavailable: true} : {id, name: id}),
  );
}

function renderTargetChips(
  tags: PickerOption[],
  getTagProps: (args: {index: number}) => Record<string, unknown> & {key: string | number},
): JSX.Element[] {
  return tags.map((option, index) => {
    const {key, ...tagProps} = getTagProps({index});
    return <Chip key={key} {...tagProps} label={option.name} color={option.unavailable ? 'error' : 'default'} />;
  });
}

function targetTypeLabel(t: (key: string) => string, targetType: AuthorizationTargetType): string {
  return t(`authorizationRules.target.type.${targetType}`);
}

function RolesField({
  ouId = undefined,
  value,
  onChange,
}: {
  ouId?: string;
  value: string[];
  onChange: (ids: string[]) => void;
}): JSX.Element {
  const {t} = useTranslation('connections');
  const {data} = useGetRolesForMapping({limit: PICKER_PAGE_SIZE, ouId});
  const options: PickerOption[] = useMemo(() => (data?.roles ?? []).map((r) => ({id: r.id, name: r.name})), [data]);
  const listComplete = data !== undefined && data.totalResults <= options.length;
  const selected = useMemo(
    () =>
      resolveSelected(value, options, listComplete, (id) =>
        t('authorizationRules.target.role.unavailable', 'Unavailable: {{id}}', {id}),
      ),
    [value, options, listComplete, t],
  );

  return (
    <Autocomplete
      multiple
      fullWidth
      options={options}
      value={selected}
      getOptionLabel={(o) => o.name}
      isOptionEqualToValue={(o, v) => o.id === v.id}
      onChange={(_event, newValue) => onChange(newValue.map((o) => o.id))}
      renderValue={renderTargetChips}
      renderInput={(params) => (
        <TextField
          {...params}
          placeholder={t('authorizationRules.target.role.placeholder')}
          slotProps={{
            ...params.slotProps,
            htmlInput: {...params.slotProps.htmlInput, 'aria-label': t('authorizationRules.target.role.label')},
          }}
        />
      )}
    />
  );
}

function GroupsField({
  ouId = undefined,
  value,
  onChange,
}: {
  ouId?: string;
  value: string[];
  onChange: (ids: string[]) => void;
}): JSX.Element {
  const {t} = useTranslation('connections');
  const {data} = useGetGroupsForMapping({limit: PICKER_PAGE_SIZE, ouId});
  const options: PickerOption[] = useMemo(() => (data?.groups ?? []).map((g) => ({id: g.id, name: g.name})), [data]);
  const listComplete = data !== undefined && data.totalResults <= options.length;
  const selected = useMemo(
    () =>
      resolveSelected(value, options, listComplete, (id) =>
        t('authorizationRules.target.group.unavailable', 'Unavailable: {{id}}', {id}),
      ),
    [value, options, listComplete, t],
  );

  return (
    <Autocomplete
      multiple
      fullWidth
      options={options}
      value={selected}
      getOptionLabel={(o) => o.name}
      isOptionEqualToValue={(o, v) => o.id === v.id}
      onChange={(_event, newValue) => onChange(newValue.map((o) => o.id))}
      renderValue={renderTargetChips}
      renderInput={(params) => (
        <TextField
          {...params}
          placeholder={t('authorizationRules.target.group.placeholder')}
          slotProps={{
            ...params.slotProps,
            htmlInput: {...params.slotProps.htmlInput, 'aria-label': t('authorizationRules.target.group.label')},
          }}
        />
      )}
    />
  );
}

/** Permissions are picked from the full hierarchy (grouped by resource server, so a single rule can
 * span more than one server) and shown as removable chips beneath the tree. */
function PermissionsField({
  ouId = undefined,
  value,
  onChange,
}: {
  ouId?: string;
  value: ResourcePermissions[];
  onChange: (value: ResourcePermissions[]) => void;
}): JSX.Element {
  const locked = useContext(LockedContext);
  const chips = value.flatMap((rp) =>
    rp.permissions.map((permission) => ({resourceServerId: rp.resourceServerId, permission})),
  );

  return (
    <Stack direction="column" spacing={1}>
      {ouId && <PermissionCatalog ouId={ouId} selected={value} onChange={onChange} readOnly={locked} />}
      {chips.length > 0 && (
        <Stack direction="row" spacing={1} useFlexGap sx={{flexWrap: 'wrap'}}>
          {chips.map((chip) => (
            <Chip
              key={`${chip.resourceServerId}:${chip.permission}`}
              size="small"
              label={chip.permission}
              onDelete={
                locked ? undefined : () => onChange(removePermissions(value, chip.resourceServerId, [chip.permission]))
              }
            />
          ))}
        </Stack>
      )}
    </Stack>
  );
}

/**
 * The generic rule-input piece for one value row: an operator picker (filtered to what `valueType`
 * allows) followed by the value being compared against. Boolean claims get a True/False picker rather
 * than freehand text, since there are only two meaningful values.
 */
function RuleValueFields({
  valueType,
  delimiter,
  operator,
  value,
  error = undefined,
  onChange,
}: {
  valueType: AuthorizationValueType;
  delimiter: string;
  operator: AuthorizationOperator;
  value: string;
  error?: boolean;
  onChange: (patch: {operator?: AuthorizationOperator; value?: string}) => void;
}): JSX.Element {
  const {t} = useTranslation('connections');
  const operators = operatorsFor(valueType, delimiter);

  return (
    <Stack direction="row" spacing={1.5} sx={{alignItems: 'center', flex: 1}}>
      <Select
        value={operator}
        onChange={(e) => onChange({operator: e.target.value as AuthorizationOperator})}
        inputProps={{'aria-label': t('authorizationRules.operator.label')}}
        sx={{minWidth: 190}}
      >
        {operators.map((op) => (
          <MenuItem key={op} value={op}>
            {t(`authorizationRules.operator.${op}`)}
          </MenuItem>
        ))}
      </Select>

      {valueType === 'boolean' ? (
        <Select
          fullWidth
          displayEmpty
          error={error}
          value={value}
          onChange={(e) => onChange({value: e.target.value})}
          renderValue={(v) =>
            v ? t(`authorizationRules.value.boolean.${v}`) : t('authorizationRules.value.placeholder')
          }
          inputProps={{'aria-label': t('authorizationRules.value.label')}}
        >
          <MenuItem value="true">{t('authorizationRules.value.boolean.true')}</MenuItem>
          <MenuItem value="false">{t('authorizationRules.value.boolean.false')}</MenuItem>
        </Select>
      ) : (
        <TextField
          fullWidth
          error={error}
          placeholder={t('authorizationRules.value.placeholder')}
          value={value}
          onChange={(e) => onChange({value: e.target.value})}
          slotProps={{htmlInput: {'aria-label': t('authorizationRules.value.label')}}}
        />
      )}
    </Stack>
  );
}

function ValueRow({
  ouId = undefined,
  claim,
  entry,
  valueType,
  delimiter,
  canRemove,
  onUpdateRule,
  onUpdateGrants,
  onRemoveValue,
}: {
  ouId?: string;
  claim: string;
  entry: KeyedAuthorizationValue;
  valueType: AuthorizationValueType;
  delimiter: string;
  canRemove: boolean;
  onUpdateRule: (patch: {operator?: AuthorizationOperator; value?: string}) => void;
  onUpdateGrants: (patch: Partial<Pick<KeyedAuthorizationValue, 'roleIds' | 'groupIds' | 'permissions'>>) => void;
  onRemoveValue: () => void;
}): JSX.Element {
  const {t} = useTranslation('connections');
  // Flags both a rule missing its own grants, and a rule with a value and grants but whose owning
  // claim is blank — either way, toAuthorizationMappings would drop it silently on save.
  const incomplete = ruleRowAttempted(entry) && !ruleRowIsComplete(claim, entry);
  const locked = useContext(LockedContext);

  return (
    <Box sx={{border: '1px dashed', borderColor: 'divider', borderRadius: 1.5, p: 1.5}}>
      <Typography variant="caption" sx={{color: 'text.secondary', fontWeight: 600}}>
        {t('authorizationRules.value.label')}
      </Typography>
      <ReadOnlyFieldset readOnly={locked}>
        <Stack direction="row" spacing={1.5} sx={{alignItems: 'center', mb: 1.5, mt: 0.5}}>
          <RuleValueFields
            valueType={valueType}
            delimiter={delimiter}
            operator={entry.operator}
            value={entry.value}
            error={incomplete}
            onChange={onUpdateRule}
          />
          {canRemove && (
            <IconButton onClick={onRemoveValue} aria-label={t('authorizationRules.value.remove')}>
              <Trash2 size={16} />
            </IconButton>
          )}
        </Stack>
      </ReadOnlyFieldset>
      <Typography variant="caption" sx={{color: 'text.secondary', fontWeight: 600}}>
        {t('authorizationRules.target.sectionLabel')}
      </Typography>
      <Stack direction="column" spacing={1.5} sx={{mt: 0.5}}>
        <ReadOnlyFieldset readOnly={locked}>
          <Stack direction="column" spacing={1.5}>
            <FormControl>
              <FormLabel sx={{mb: 0.75}}>{t('authorizationRules.target.type.role')}</FormLabel>
              <RolesField ouId={ouId} value={entry.roleIds} onChange={(roleIds) => onUpdateGrants({roleIds})} />
            </FormControl>
            <FormControl>
              <FormLabel sx={{mb: 0.75}}>{t('authorizationRules.target.type.group')}</FormLabel>
              <GroupsField ouId={ouId} value={entry.groupIds} onChange={(groupIds) => onUpdateGrants({groupIds})} />
            </FormControl>
          </Stack>
        </ReadOnlyFieldset>
        <FormControl>
          <FormLabel sx={{mb: 0.75}}>{t('authorizationRules.target.type.permission')}</FormLabel>
          <PermissionsField
            ouId={ouId}
            value={entry.permissions}
            onChange={(permissions) => onUpdateGrants({permissions})}
          />
        </FormControl>
      </Stack>
    </Box>
  );
}

function MappingRow({
  ouId = undefined,
  mapping,
  servers,
  serversComplete,
  onChange,
  onRemove,
}: {
  ouId?: string;
  mapping: KeyedAuthorizationMapping;
  servers: PickerOption[];
  serversComplete: boolean;
  onChange: (patch: Partial<KeyedAuthorizationMapping>) => void;
  onRemove: () => void;
}): JSX.Element {
  const {t} = useTranslation('connections');

  /** Resets any rule left on an operator that `valueType`/`delimiter` no longer allows to that
   * combination's default operator, leaving every other rule untouched. */
  const reconcileOperators = (
    values: KeyedAuthorizationValue[],
    valueType: AuthorizationValueType,
    delimiter: string,
  ): KeyedAuthorizationValue[] => {
    const validOperators = operatorsFor(valueType, delimiter);
    const fallbackOperator = defaultOperatorFor(valueType, delimiter);
    return values.map((v) => (validOperators.includes(v.operator) ? v : {...v, operator: fallbackOperator}));
  };

  /** Changing valueType or delimiter can change which operators are valid (e.g. leaving "number",
   * switching to "array", or setting/clearing a delimiter on a "string" mapping): any rule left on an
   * operator that's no longer valid resets to the new state's default operator. Delimiter is also
   * forced back to "" whenever valueType isn't "string", since the backend rejects a non-empty
   * delimiter on any other value type. */
  const updateValueConfig = (patch: Partial<Pick<KeyedAuthorizationMapping, 'valueType' | 'delimiter'>>): void => {
    const merged = {...mapping, ...patch};
    const delimiter = merged.valueType === 'string' ? merged.delimiter : '';
    onChange({...patch, delimiter, values: reconcileOperators(merged.values, merged.valueType, delimiter)});
  };

  /** Toggling into Advanced can surface rules seeded (or left) on an operator that's invalid for the
   * mapping's current valueType/delimiter — e.g. a delimiter set while still in the simple/direct
   * mode, which is only ever validated against operators once a rule table exists to check it
   * against. Reconcile on every toggle, in both directions, so the operator picker is never left
   * showing a value it doesn't itself offer. */
  const toggleAdvanced = (isAdvanced: boolean): void =>
    onChange({isAdvanced, values: reconcileOperators(mapping.values, mapping.valueType, mapping.delimiter)});

  const updateRule = (valueKey: number, patch: {operator?: AuthorizationOperator; value?: string}): void =>
    onChange({values: mapping.values.map((v) => (v.key === valueKey ? {...v, ...patch} : v))});

  const updateGrants = (
    valueKey: number,
    patch: Partial<Pick<KeyedAuthorizationValue, 'roleIds' | 'groupIds' | 'permissions'>>,
  ): void => onChange({values: mapping.values.map((v) => (v.key === valueKey ? {...v, ...patch} : v))});

  const addValue = (): void =>
    onChange({values: [...mapping.values, newValueRow(defaultOperatorFor(mapping.valueType, mapping.delimiter))]});

  const removeValue = (valueKey: number): void => onChange({values: mapping.values.filter((v) => v.key !== valueKey)});
  const locked = useContext(LockedContext);

  return (
    <Box
      sx={{border: '1px solid', borderColor: 'divider', borderRadius: 2, p: 2}}
      data-testid={`authorization-mapping-${mapping.key}`}
    >
      <ReadOnlyFieldset readOnly={locked}>
        <Stack direction="row" spacing={2} sx={{alignItems: 'flex-start', mb: 2}}>
          <TextField
            labelPlacement="top"
            label={t('authorizationRules.claim.label')}
            sx={{flex: 1}}
            placeholder={t('authorizationRules.claim.placeholder')}
            value={mapping.claim}
            onChange={(e) => onChange({claim: e.target.value})}
            error={mappingIsAttempted(mapping) && mapping.claim.trim() === ''}
            slotProps={{htmlInput: {'aria-label': t('authorizationRules.claim.label')}}}
          />
          {mapping.isAdvanced && (
            <FormControl sx={{width: 160}}>
              <FormLabel sx={{mb: 0.75}}>{t('authorizationRules.valueType.label')}</FormLabel>
              <Select
                value={mapping.valueType}
                onChange={(e) => updateValueConfig({valueType: e.target.value as AuthorizationValueType})}
                inputProps={{'aria-label': t('authorizationRules.valueType.label')}}
              >
                {VALUE_TYPES.map((vt) => (
                  <MenuItem key={vt} value={vt}>
                    {t(`authorizationRules.valueType.${vt}`)}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
          )}
          {(!mapping.isAdvanced || mapping.valueType === 'string') && (
            <FormControl sx={{width: 220}}>
              <FormLabel sx={{mb: 0.75}}>{t('authorizationRules.delimiter.label')}</FormLabel>
              <DelimiterField
                value={mapping.delimiter}
                onChange={(delimiter) => (mapping.isAdvanced ? updateValueConfig({delimiter}) : onChange({delimiter}))}
              />
            </FormControl>
          )}
          <IconButton color="error" onClick={onRemove} aria-label={t('authorizationRules.mapping.remove')}>
            <Trash2 size={16} />
          </IconButton>
        </Stack>

        <Stack
          direction="row"
          spacing={2}
          onClick={locked ? undefined : () => toggleAdvanced(!mapping.isAdvanced)}
          sx={{alignItems: 'center', justifyContent: 'space-between', cursor: locked ? 'default' : 'pointer'}}
        >
          <Typography variant="body2" sx={{fontWeight: 600}}>
            {t('authorizationMapping.advanced.toggle.label')}
          </Typography>
          <Switch
            checked={mapping.isAdvanced}
            onChange={(e) => toggleAdvanced(e.target.checked)}
            onClick={(e) => e.stopPropagation()}
            slotProps={{input: {role: 'switch', 'aria-label': t('authorizationMapping.advanced.toggle.label')}}}
          />
        </Stack>
      </ReadOnlyFieldset>
      <Typography variant="caption" sx={{color: 'text.secondary', mb: 2, display: 'block'}}>
        {t('authorizationMapping.advanced.toggle.helper')}
      </Typography>

      {mapping.isAdvanced ? (
        <>
          <Typography variant="body2" sx={{color: 'text.secondary', fontWeight: 600}}>
            {t('authorizationRules.values.title')}
          </Typography>
          <Typography variant="caption" sx={{color: 'text.secondary', mb: 1, display: 'block'}}>
            {t('authorizationRules.values.helper')}
          </Typography>
          <Stack direction="column" spacing={1.5}>
            {mapping.values.map((entry) => (
              <ValueRow
                key={entry.key}
                ouId={ouId}
                claim={mapping.claim}
                entry={entry}
                valueType={mapping.valueType}
                delimiter={mapping.delimiter}
                canRemove={mapping.values.length > 1}
                onUpdateRule={(patch) => updateRule(entry.key, patch)}
                onUpdateGrants={(patch) => updateGrants(entry.key, patch)}
                onRemoveValue={() => removeValue(entry.key)}
              />
            ))}
          </Stack>
          {!locked && (
            <Button variant="text" size="small" startIcon={<Plus size={16} />} onClick={addValue} sx={{mt: 1.5}}>
              {t('authorizationRules.value.add')}
            </Button>
          )}
        </>
      ) : (
        <ReadOnlyFieldset readOnly={locked}>
          <Stack direction="row" spacing={2}>
            <FormControl sx={{width: 200}}>
              <FormLabel sx={{mb: 0.75}}>{t('authorizationRules.targetType.label')}</FormLabel>
              <Select
                value={mapping.targetType}
                onChange={(e) =>
                  onChange({targetType: e.target.value as AuthorizationTargetType, resourceServerId: ''})
                }
                inputProps={{'aria-label': t('authorizationRules.targetType.label')}}
              >
                {TARGET_TYPES.map((type) => (
                  <MenuItem key={type} value={type}>
                    {targetTypeLabel(t, type)}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>

            {mapping.targetType === 'permission' && (
              <FormControl sx={{flex: 1}}>
                <FormLabel sx={{mb: 0.75}}>{t('authorizationRules.target.resourceServer.label')}</FormLabel>
                <Select
                  fullWidth
                  displayEmpty
                  value={mapping.resourceServerId}
                  onChange={(e) => onChange({resourceServerId: e.target.value})}
                  renderValue={(value) => {
                    const known = servers.find((s) => s.id === value);
                    if (known) {
                      return known.name;
                    }
                    if (value) {
                      return serversComplete
                        ? t('authorizationRules.target.resourceServer.unavailable', 'Unavailable: {{id}}', {id: value})
                        : value;
                    }
                    return t('authorizationRules.target.resourceServer.placeholder');
                  }}
                  inputProps={{'aria-label': t('authorizationRules.target.resourceServer.label')}}
                >
                  {servers.map((server) => (
                    <MenuItem key={server.id} value={server.id}>
                      {server.name}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}
          </Stack>
        </ReadOnlyFieldset>
      )}
    </Box>
  );
}

export default function AuthorizationMappingSection({
  ouId = undefined,
  initialRuleConfig = undefined,
  initialDirectConfig = undefined,
  onRuleChange,
  onDirectChange,
  description = undefined,
  readOnly = false,
}: AuthorizationMappingSectionProps): JSX.Element {
  const {t} = useTranslation('connections');
  const {data: serversData} = useGetResourceServers({limit: PICKER_PAGE_SIZE, ouId, enabled: Boolean(ouId)});
  const listed = serversData?.resourceServers ?? [];
  // A connection maps only to the resource servers its organization unit owns, so the ones shared with it are left
  // out.
  const servers: PickerOption[] = listed.filter((s) => s.isOwnedByOU !== false).map((s) => ({id: s.id, name: s.name}));
  const serversComplete = serversData !== undefined && serversData.totalResults <= listed.length;

  const [mappings, setMappings] = useState<KeyedAuthorizationMapping[]>(() =>
    fromAuthorizationMappings(initialDirectConfig, initialRuleConfig),
  );

  const emit = (next: KeyedAuthorizationMapping[]): void => {
    setMappings(next);
    // A row that's been touched but isn't complete on its active side is dropped silently by
    // toAuthorizationMappings rather than saved, so it must block save here too — otherwise the
    // visual error on an advanced row's value is the only sign anything was lost.
    const hasIncompleteRow = next.some((m) => mappingIsAttempted(m) && !mappingIsComplete(m));
    const {rules, direct} = toAuthorizationMappings(next);
    onRuleChange(rules, !hasIncompleteRow);
    onDirectChange(direct, !hasIncompleteRow);
  };

  const addMapping = (): void => emit([...mappings, newAuthorizationMapping()]);

  const updateMapping = (key: number, patch: Partial<KeyedAuthorizationMapping>): void =>
    emit(mappings.map((m) => (m.key === key ? {...m, ...patch} : m)));

  const removeMapping = (key: number): void => emit(mappings.filter((m) => m.key !== key));

  return (
    <LockedContext.Provider value={readOnly}>
      <SettingsCard
        title={t('authorizationMapping.title')}
        description={
          description ??
          t(
            'authorizationMapping.description',
            'Map values this provider asserts, such as group membership, to local roles, groups, or permissions.',
          )
        }
      >
        <Stack direction="column" spacing={2.5}>
          {mappings.map((mapping) => (
            <MappingRow
              key={mapping.key}
              ouId={ouId}
              mapping={mapping}
              servers={servers}
              serversComplete={serversComplete}
              onChange={(patch) => updateMapping(mapping.key, patch)}
              onRemove={() => removeMapping(mapping.key)}
            />
          ))}

          {!readOnly && (
            <Box>
              <Button variant="text" color="primary" size="small" startIcon={<Plus size={16} />} onClick={addMapping}>
                {t('authorizationRules.mapping.add')}
              </Button>
            </Box>
          )}
        </Stack>
      </SettingsCard>
    </LockedContext.Provider>
  );
}
