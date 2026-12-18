// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {createOxygenTheme, OxygenTheme, type OxygenThemeType} from '@wso2/oxygen-ui';

/** ThunderID's typeface. */
const INTER = "'Inter Variable', sans-serif";

/** The typography variants Oxygen's default theme gives a typeface of its own. */
const TYPOGRAPHY_VARIANTS = [
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'subtitle1',
  'subtitle2',
  'body1',
  'body2',
  'button',
  'caption',
  'overline',
] as const;

/**
 * DefaultTheme - The default theme for ThunderID applications
 * Features: Electric blue primary, indigo secondary, deep purple dark backgrounds with ambient glow
 * Evokes intelligence, creativity, and cutting-edge AI aesthetics
 */
/**
 * Oxygen's own Button variants, such as its `gradient` colour. ThunderID's theme keeps them, as a theme's variants
 * replace the base theme's. Typed here, as their inferred type is internal to MUI and the theme's type can't name it.
 */
const oxygenButtonVariants: unknown[] = OxygenTheme.components?.MuiButton?.variants ?? [];

export const DefaultThemeConfig = {
  colorSchemes: {
    light: {
      palette: {
        // Explicit transparency channels: Oxygen freezes these at its own palette during the theme merge.
        primary: {
          main: '#3688FF',
          mainChannel: '54 136 255',
          dark: '#2d78e0',
          darkChannel: '45 120 224',
          light: '#6ba8f5',
          lightChannel: '107 168 245',
          contrastText: '#ffffff',
        },
        secondary: {
          main: '#5498b4',
          mainChannel: '84 152 180',
          dark: '#2d8eac',
          darkChannel: '45 142 172',
          light: '#85cde3',
          lightChannel: '133 205 227',
          contrastText: '#ffffff',
        },
        warning: {
          main: '#f59e0b',
          mainChannel: '245 158 11',
          contrastText: '#ffffff',
        },
        error: {
          main: '#ef4444',
          mainChannel: '239 68 68',
          contrastText: '#ffffff',
        },
        info: {
          main: '#8bf9fa',
          mainChannel: '139 249 250',
          contrastText: '#0a1628',
        },
        success: {
          main: '#10b981',
          mainChannel: '16 185 129',
          contrastText: '#ffffff',
        },
        background: {
          default: '#ffffff',
          paper: '#ffffff7f',
          acrylic: '#ffffff36',
        },
        text: {
          primary: '#181818',
          secondary: 'rgba(24, 24, 24, 0.72)',
        },
        // Explicit disabled Switch shades.
        Switch: {
          primaryDisabledColor: '#b2d1ff',
          secondaryDisabledColor: '#bed7e2',
        },
        // Oxygen gives these its own orange; ThunderID's blues take their place. Light mode uses the darker blue
        // for text, which reads on light surfaces.
        accent: {
          main: '#2d78e0',
          mainChannel: '45 120 224',
          light: '#3688FF',
          lightChannel: '54 136 255',
          dark: '#1d5eb4',
          darkChannel: '29 94 180',
          contrastText: '#ffffff',
        },
        Button: {
          outlinedColor: '#2d78e0',
          textHoverColor: '#2d78e0',
          containedSecondaryHoverBg: '#2d8eac',
          containedSecondaryHoverColor: '#ffffff',
          containedSecondaryActiveColor: '#ffffff',
          focusRing: '#3688FF',
        },
        Breadcrumbs: {
          linkHoverColor: '#2d78e0',
        },
        Link: {
          hoverColor: '#2d78e0',
          primaryColor: '#2d78e0',
        },
      },
    },
    dark: {
      palette: {
        // Explicit transparency channels: Oxygen freezes these at its own palette during the theme merge.
        primary: {
          main: '#3688FF',
          mainChannel: '54 136 255',
          dark: '#2d78e0',
          darkChannel: '45 120 224',
          light: '#6ba8f5',
          lightChannel: '107 168 245',
          contrastText: '#ffffff',
        },
        secondary: {
          main: '#5498b4',
          mainChannel: '84 152 180',
          dark: '#2d8eac',
          darkChannel: '45 142 172',
          light: '#85cde3',
          lightChannel: '133 205 227',
          contrastText: '#0a2230',
        },
        warning: {
          main: '#f59e0b',
          mainChannel: '245 158 11',
          contrastText: '#ffffff',
        },
        error: {
          main: '#ef4444',
          mainChannel: '239 68 68',
          contrastText: '#ffffff',
        },
        info: {
          main: '#8bf9fa',
          mainChannel: '139 249 250',
          contrastText: '#0a1628',
        },
        success: {
          main: '#10b981',
          mainChannel: '16 185 129',
          contrastText: '#ffffff',
        },
        background: {
          default: '#060d1a',
          paper: '#0a162875',
          acrylic: '#0a162875',
        },
        text: {
          primary: '#FFFFFF',
          secondary: 'rgba(255, 255, 255, 0.7)',
        },
        // Explicit disabled Switch shades.
        Switch: {
          primaryDisabledColor: '#183d72',
          secondaryDisabledColor: '#254450',
        },
        // Oxygen gives these its own orange; ThunderID's blues take their place.
        accent: {
          main: '#3688FF',
          mainChannel: '54 136 255',
          light: '#6ba8f5',
          lightChannel: '107 168 245',
          dark: '#2d78e0',
          darkChannel: '45 120 224',
          contrastText: '#ffffff',
        },
        Button: {
          outlinedColor: '#3688FF',
          textHoverColor: '#6ba8f5',
          containedSecondaryHoverBg: '#2d8eac',
          containedSecondaryHoverColor: '#ffffff',
          containedSecondaryActiveColor: '#ffffff',
          focusRing: '#6ba8f5',
        },
        Breadcrumbs: {
          linkHoverColor: '#6ba8f5',
        },
        Link: {
          hoverColor: '#6ba8f5',
          primaryColor: '#6ba8f5',
        },
      },
    },
  },
  shape: {
    borderRadius: 8,
  },
  // Inter, which Oxygen loads with its base fonts. Oxygen's default theme names Sora on every variant, so each one is
  // set here too.
  typography: {
    fontFamily: INTER,
    ...Object.fromEntries(TYPOGRAPHY_VARIANTS.map((variant) => [variant, {fontFamily: INTER}])),
  },
  blur: {
    none: 'none',
    light: 'blur(5px)',
    medium: 'blur(10px)',
    heavy: 'blur(15px)',
  },
  gradient: {
    primary: 'linear-gradient(90deg, #3688FF 0%, #1d5eb4 100%)',
    secondary: 'linear-gradient(90deg, #3688FF 0%, #1d5eb4 100%)',
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        "html[data-color-scheme='dark'] body": {
          backgroundAttachment: 'fixed',
          backgroundImage:
            'radial-gradient(circle at 15% 50%, rgb(0 136 255 / 13%) 0%, rgb(6 13 26 / 0%) 40% 70%), ' +
            'radial-gradient(circle at 65% 30%, rgb(0 127 242 / 22%) 10%, rgba(6, 13, 26, 0%) 60% 40%), ' +
            'radial-gradient(circle at center, rgba(0, 0, 0, 0.6) 0%, var(--oxygen-palette-background-default) 100%)',
          backgroundBlendMode: 'screen',
        },
        "html[data-color-scheme='light'] body": {
          backgroundAttachment: 'fixed',
          backgroundImage:
            'radial-gradient(circle at 65% 30%, rgb(0 127 242 / 19%) 10%, rgba(0, 0, 0, 0) 60% 40%),' +
            'radial-gradient(circle at 15% 50%, rgb(187 187 187 / 22%) 1%, rgb(0 0 0 / 0%) 40% 70%),' +
            'radial-gradient(circle at center, rgba(255, 255, 255, 0.6) 0%, var(--oxygen-palette-background-default) 100%)',
        },
      },
    },
    MuiTypography: {
      styleOverrides: {
        h5: {
          fontWeight: 500,
        },
      },
    },
    MuiPaper: {
      styleOverrides: {
        root: ({theme}: {theme: OxygenThemeType}) => ({
          backgroundColor: theme.vars.palette.background.paper,
          WebkitBackdropFilter: theme.blur.medium,
          backdropFilter: theme.blur.medium,
          backgroundImage: 'none',
          // In light mode, a Paper nested inside another Paper compounds the translucent
          // grey tint into a muddy double-tinted box, so nested surfaces get a lighter,
          // near-white tint instead of re-applying the same grey. Dark mode already reads
          // well when the tint stacks, so it's left untouched.
          "html[data-color-scheme='light'] .MuiPaper-root &:not(.MuiAlert-root)": {
            backgroundColor: 'rgba(255, 255, 255, 0.22)',
            WebkitBackdropFilter: 'none',
            backdropFilter: 'none',
            border: 'none',
          },
        }),
      },
    },
    MuiButton: {
      styleOverrides: {
        // This replaces Oxygen's own root style, so the pill shape and sentence-case labels it gives are set here too.
        root: {
          // Pill-shaped everywhere, as the console's home page draws its buttons.
          borderRadius: 100,
          textTransform: 'none',
          fontWeight: 500,
          transition: 'all 0.3s ease-in-out',
        },
        sizeSmall: {
          padding: '4px 10px',
          gap: '4px',
          '& .MuiButton-startIcon': {
            marginRight: '0',
          },
        },
        text: ({theme}: {theme: OxygenThemeType}) => ({
          color: theme.vars.palette.text.primary,
          '&:hover': {
            backgroundColor: `rgba(${theme.vars.palette.primary.mainChannel} / 0.06)`,
            color: theme.vars.palette.text.primary,
          },
        }),
      },
      // MUI v9 no longer applies combined keys such as `containedPrimary`, and Oxygen styles each variant and colour
      // pair in its own variants, which outrank the overrides above. So ThunderID's pairs follow Oxygen's here: the
      // theme merge replaces arrays, so Oxygen's variants (such as its `gradient` colour) are kept first, and the
      // later of two matching variants wins.
      variants: [
        ...oxygenButtonVariants,
        // Oxygen fills contained primary with solid primary.main, and white on #3688FF misses WCAG AA contrast.
        // ThunderID's buttons keep the blue gradient they had before Oxygen 0.27, with a white label throughout.
        {
          props: {variant: 'contained', color: 'primary'},
          style: ({theme}: {theme: OxygenThemeType}) => ({
            backgroundImage: theme.gradient.primary,
            color: '#ffffff',
            '&:hover, &.Mui-focusVisible, &:active': {
              backgroundImage: theme.gradient.primary,
              color: '#ffffff',
            },
            // Disabled keeps Oxygen's flat disabled fill.
            '&.Mui-disabled': {
              backgroundImage: 'none',
            },
          }),
        },
        {
          props: {variant: 'contained', color: 'secondary'},
          style: ({theme}: {theme: OxygenThemeType}) => ({
            '&:hover': {
              backgroundColor: theme.vars.palette.secondary.dark,
            },
          }),
        },
        // Oxygen's outlined primary presses to its orange, so it is replaced with ThunderID's.
        {
          props: {variant: 'outlined', color: 'primary'},
          style: ({theme}: {theme: OxygenThemeType}) => ({
            color: theme.vars.palette.primary.main,
            borderColor: theme.vars.palette.primary.main,
            '&:hover, &.Mui-focusVisible': {
              backgroundColor: `rgba(${theme.vars.palette.primary.mainChannel} / 0.06)`,
              borderColor: theme.vars.palette.primary.main,
              color: theme.vars.palette.primary.main,
            },
            '&:active': {
              backgroundColor: `rgba(${theme.vars.palette.primary.mainChannel} / 0.12)`,
              borderColor: theme.vars.palette.primary.dark,
              color: theme.vars.palette.primary.main,
            },
          }),
        },
        {
          props: {variant: 'outlined', color: 'secondary'},
          style: ({theme}: {theme: OxygenThemeType}) => ({
            color: theme.vars.palette.secondary.main,
            borderColor: theme.vars.palette.secondary.main,
            '&:hover': {
              backgroundColor: `rgba(${theme.vars.palette.secondary.mainChannel} / 0.06)`,
              borderColor: theme.vars.palette.secondary.main,
            },
          }),
        },
        // Text buttons read as text, as the `text` override above has them, not in Oxygen's link colours.
        {
          props: {variant: 'text', color: 'primary'},
          style: ({theme}: {theme: OxygenThemeType}) => ({
            color: theme.vars.palette.text.primary,
            '&:hover, &.Mui-focusVisible': {
              backgroundColor: `rgba(${theme.vars.palette.primary.mainChannel} / 0.06)`,
              color: theme.vars.palette.text.primary,
            },
          }),
        },
        {
          props: {variant: 'text', color: 'secondary'},
          style: ({theme}: {theme: OxygenThemeType}) => ({
            color: theme.vars.palette.secondary.main,
            '&:hover': {
              backgroundColor: `rgba(${theme.vars.palette.secondary.mainChannel} / 0.06)`,
            },
          }),
        },
      ],
    },
    // Oxygen's Fab hovers and presses to its orange; ThunderID's blues take their place.
    MuiFab: {
      styleOverrides: {
        primary: ({theme}: {theme: OxygenThemeType}) => ({
          '&:hover': {
            backgroundColor: theme.vars.palette.primary.dark,
          },
          '&:active': {
            backgroundColor: theme.vars.palette.primary.dark,
            color: theme.vars.palette.primary.contrastText,
          },
        }),
      },
    },
    MuiChip: {
      styleOverrides: {
        outlined: {
          borderColor: 'currentColor',
        },
      },
    },
    MuiAlert: {
      styleOverrides: {
        standardError: {
          "html[data-color-scheme='light'] &": {
            border: '1px solid rgba(239, 68, 68, 0.3)',
          },
        },
        standardWarning: {
          "html[data-color-scheme='light'] &": {
            border: '1px solid rgba(245, 158, 11, 0.3)',
          },
        },
        standardSuccess: {
          "html[data-color-scheme='light'] &": {
            border: '1px solid rgba(16, 185, 129, 0.3)',
          },
        },
        standardInfo: {
          "html[data-color-scheme='light'] &": {
            backgroundColor: '#e3f2fd',
            color: '#0d3b66',
            border: '1px solid rgba(45, 120, 224, 0.3)',
            '& .MuiAlert-icon': {
              color: '#2d78e0',
            },
          },
        },
      },
    },
    MuiLinearProgress: {
      defaultProps: {
        color: 'primary',
      },
      styleOverrides: {
        root: ({theme}: {theme: OxygenThemeType}) => ({
          '&.MuiLinearProgress-colorPrimary': {
            backgroundColor: `rgba(${theme.vars.palette.primary.mainChannel} / 0.2)`,
          },
        }),
        bar: ({theme}: {theme: OxygenThemeType}) => ({
          '&.MuiLinearProgress-barColorPrimary': {
            backgroundColor: theme.vars.palette.primary.main,
          },
        }),
      },
    },
    MuiLink: {
      styleOverrides: {
        root: ({theme}: {theme: OxygenThemeType}) => ({
          color: theme.vars.palette.primary.main,
          textDecoration: 'underline',
        }),
      },
    },
    MuiTextField: {
      defaultProps: {
        size: 'small',
      },
    },
    MuiFormLabel: {
      styleOverrides: {
        // Required markers stay red in every field state, matching the hand-drawn asterisks.
        asterisk: ({theme}: {theme: OxygenThemeType}) => ({
          color: theme.vars.palette.error.main,
        }),
      },
    },
    MuiFormHelperText: {
      styleOverrides: {
        root: {
          fontStyle: 'italic',
          margin: '4px 2px 0',
        },
      },
    },
    MuiOutlinedInput: {
      styleOverrides: {
        root: ({theme}: {theme: OxygenThemeType}) => ({
          // Read-only fields aren't editable, so their border should stay a plain neutral
          // divider color at all times — idle, hovered, or focused (readOnly, unlike
          // disabled, can still receive focus) — instead of MUI's default accent-colored
          // highlight. Applies in both color schemes.
          '&.MuiInputBase-readOnly .MuiOutlinedInput-notchedOutline, &.MuiInputBase-readOnly:hover .MuiOutlinedInput-notchedOutline, &.MuiInputBase-readOnly.Mui-focused .MuiOutlinedInput-notchedOutline':
            {
              borderColor: theme.vars.palette.divider,
              borderWidth: '1px',
            },
          // In light mode, a transparent input blends into the tinted card behind it and
          // reads as disabled. Give it a solid near-white fill and a firmer border so it's
          // clearly a distinct, interactive surface. Dark mode already has enough contrast
          // and is left untouched.
          "html[data-color-scheme='light'] &": {
            backgroundColor: 'rgba(255, 255, 255, 0.7)',
            '& .MuiOutlinedInput-notchedOutline': {
              borderColor: 'rgba(54, 136, 255, 0.35)',
            },
            '&:hover:not(.Mui-disabled):not(.MuiInputBase-readOnly) .MuiOutlinedInput-notchedOutline': {
              borderColor: 'rgba(54, 136, 255, 0.6)',
            },
            // Disabled and read-only are both non-editable, so they share the same muted
            // treatment: no blue tint, just a plain neutral border that doesn't invite input.
            '&.Mui-disabled, &.MuiInputBase-readOnly': {
              backgroundColor: 'rgba(255, 255, 255, 0.3)',
              '& .MuiOutlinedInput-notchedOutline': {
                borderColor: 'rgba(24, 24, 24, 0.15)',
              },
            },
          },
          // Mirror of the light-mode treatment above: give editable fields a translucent
          // black fill (instead of white) so they read as distinct surfaces against dark
          // backgrounds too, with the same disabled/read-only muting.
          "html[data-color-scheme='dark'] &": {
            backgroundColor: 'rgba(0, 0, 0, 0.25)',
            '& .MuiOutlinedInput-notchedOutline': {
              borderColor: 'rgba(54, 136, 255, 0.35)',
            },
            '&:hover:not(.Mui-disabled):not(.MuiInputBase-readOnly) .MuiOutlinedInput-notchedOutline': {
              borderColor: 'rgba(54, 136, 255, 0.6)',
            },
            '&.Mui-disabled, &.MuiInputBase-readOnly': {
              backgroundColor: 'rgba(0, 0, 0, 0.15)',
            },
          },
        }),
      },
    },
    MuiSelect: {
      defaultProps: {
        size: 'small',
      },
    },
    MuiAutocomplete: {
      defaultProps: {
        size: 'small',
      },
      styleOverrides: {
        option: {
          '&.Mui-focused, &[data-focus="true"]': {
            backgroundColor: 'var(--oxygen-palette-action-hover) !important',
          },
          '&[aria-selected="true"]': {
            backgroundColor: 'var(--oxygen-palette-action-selected) !important',
          },
          '&[aria-selected="true"].Mui-focused, &[aria-selected="true"][data-focus="true"]': {
            backgroundColor: 'var(--oxygen-palette-action-selected) !important',
          },
        },
      },
    },
    MuiDataGrid: {
      styleOverrides: {
        panelContent: {
          "html[data-color-scheme='dark'] &": {
            '--DataGrid-t-color-background-overlay': '#091522f0',
          },
          "html[data-color-scheme='light'] &": {
            '--DataGrid-t-color-background-overlay': '#d6dce3eb',
          },
        },
      },
    },
    MuiPopover: {
      styleOverrides: {
        paper: ({theme}: {theme: OxygenThemeType}) => ({
          backgroundColor: theme.vars.palette.background.paper,
          WebkitBackdropFilter: theme.blur.medium,
          backdropFilter: theme.blur.medium,
          backgroundImage: 'none',
        }),
      },
    },
    MuiDialog: {
      styleOverrides: {
        root: ({theme}: {theme: OxygenThemeType}) => ({
          '& .MuiBackdrop-root': {
            WebkitBackdropFilter: theme.blur.light,
            backdropFilter: theme.blur.light,
          },
        }),
        paper: ({theme}: {theme: OxygenThemeType}) => ({
          backgroundColor: theme.vars.palette.background.default,
          WebkitBackdropFilter: 'none',
          backdropFilter: 'none',
        }),
      },
    },
  },
};

const DefaultTheme = createOxygenTheme(DefaultThemeConfig, OxygenTheme);

export default DefaultTheme;
