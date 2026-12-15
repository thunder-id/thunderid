// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {render, screen} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import {ApplicationCreateFlowSignInApproach} from '../../../models/application-create-flow';
import ConfigureDesign, {type ConfigureDesignProps} from '../ConfigureDesign';

// Mock the Packages
vi.mock('@thunderid/design');

const mockConfig = vi.hoisted(() => ({productName: ''}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: () => {
      const context = actual.useConfig();
      if (!mockConfig.productName) {
        return context;
      }
      return {
        ...context,
        config: {...context.config, brand: {...context.config.brand, product_name: mockConfig.productName}},
      };
    },
  };
});

vi.mock('@/hooks/useApplicationCreateContext', () => ({
  default: () => ({
    ouDefaults: {signIn: false, signUp: false, recovery: false, signOut: false, theme: false, layout: false},
    selectedTemplateConfig: null,
  }),
}));

const {useGetThemes, useGetTheme, useGetLayouts, useGetLayout} = await import('@thunderid/design');

describe('ConfigureDesign', () => {
  const mockOnThemeSelect = vi.fn();
  const mockOnLayoutSelect = vi.fn();

  const defaultProps: ConfigureDesignProps = {
    onThemeSelect: mockOnThemeSelect,
    onLayoutSelect: mockOnLayoutSelect,
    selectedApproach: ApplicationCreateFlowSignInApproach.REDIRECT_BASED,
    onApproachChange: vi.fn(),
    showApproachSection: false,
  };

  beforeEach(() => {
    mockConfig.productName = '';
    vi.clearAllMocks();

    vi.mocked(useGetThemes).mockReturnValue({
      data: undefined,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetThemes>);

    vi.mocked(useGetTheme).mockReturnValue({
      data: undefined,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetTheme>);

    vi.mocked(useGetLayouts).mockReturnValue({
      data: undefined,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetLayouts>);

    vi.mocked(useGetLayout).mockReturnValue({
      data: undefined,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetLayout>);
  });

  const renderComponent = (props: Partial<ConfigureDesignProps> = {}) =>
    render(<ConfigureDesign {...defaultProps} {...props} />);

  it('should render the component with title', () => {
    renderComponent();

    expect(screen.getByRole('heading', {level: 1})).toBeInTheDocument();
  });

  it('should render subtitle', () => {
    renderComponent();

    expect(screen.getByText('Customize the appearance of your application')).toBeInTheDocument();
  });

  describe('onReadyChange callback', () => {
    it('should call onReadyChange with true on mount', () => {
      const mockOnReadyChange = vi.fn();
      renderComponent({onReadyChange: mockOnReadyChange});

      expect(mockOnReadyChange).toHaveBeenCalledWith(true);
    });
  });

  describe('Sign-in approach', () => {
    it('renders both approach options and reflects the selected one', () => {
      renderComponent({
        showApproachSection: true,
        selectedApproach: ApplicationCreateFlowSignInApproach.EMBEDDED,
      });

      expect(screen.getByText('Sign-in approach')).toBeInTheDocument();
      expect(screen.getByText(/Redirect to .* Gate/)).toBeInTheDocument();
      expect(screen.getByText('Bring your own UI')).toBeInTheDocument();
      expect(screen.getAllByRole('radio')[1]).toBeChecked();
    });

    it('calls onApproachChange when a different card is clicked', async () => {
      const onApproachChange = vi.fn();
      const user = userEvent.setup();

      renderComponent({
        showApproachSection: true,
        selectedApproach: ApplicationCreateFlowSignInApproach.REDIRECT_BASED,
        onApproachChange,
      });

      await user.click(screen.getAllByRole('radio')[1]);

      expect(onApproachChange).toHaveBeenCalledWith(ApplicationCreateFlowSignInApproach.EMBEDDED);
    });

    it('labels the hosted sign-in preview logo with the configured product name', () => {
      mockConfig.productName = 'Acme IAM';
      renderComponent({showApproachSection: true});

      expect(screen.getAllByAltText('Acme IAM').length).toBeGreaterThan(0);
    });

    it('hides the embedded option when allowEmbeddedApproach is false', () => {
      renderComponent({
        showApproachSection: true,
        allowEmbeddedApproach: false,
        selectedApproach: ApplicationCreateFlowSignInApproach.REDIRECT_BASED,
      });

      expect(screen.getByText(/Redirect to .* Gate/)).toBeInTheDocument();
      expect(screen.queryByText('Bring your own UI')).not.toBeInTheDocument();
      expect(screen.getAllByRole('radio')).toHaveLength(1);
    });
  });

  describe('Theme selection', () => {
    const mockThemeDetails = {
      id: 'theme-1',
      displayName: 'Corporate Blue',
      theme: {
        colorSchemes: {
          light: {
            colors: {
              primary: {
                main: '#123456',
              },
            },
          },
        },
      },
    };

    const mockThemesList = [
      {id: 'theme-1', displayName: 'Corporate Blue'},
      {id: 'theme-2', displayName: 'Sunset Orange'},
    ];

    it('should render theme cards when themes are available', () => {
      vi.mocked(useGetThemes).mockReturnValue({
        data: {themes: mockThemesList},
        isLoading: false,
        error: null,
      } as ReturnType<typeof useGetThemes>);

      vi.mocked(useGetTheme).mockReturnValue({
        data: mockThemeDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetTheme>);

      renderComponent();

      expect(screen.getByText('Corporate Blue')).toBeInTheDocument();
      expect(screen.getByText('Sunset Orange')).toBeInTheDocument();
    });

    it('should render a card for each theme', () => {
      vi.mocked(useGetThemes).mockReturnValue({
        data: {themes: mockThemesList},
        isLoading: false,
        error: null,
      } as ReturnType<typeof useGetThemes>);

      vi.mocked(useGetTheme).mockReturnValue({
        data: mockThemeDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetTheme>);

      renderComponent();

      expect(screen.getByTestId('theme-card-theme-1')).toBeInTheDocument();
      expect(screen.getByTestId('theme-card-theme-2')).toBeInTheDocument();
    });

    it('should call onThemeSelect with theme details when theme is loaded', () => {
      vi.mocked(useGetThemes).mockReturnValue({
        data: {themes: mockThemesList},
        isLoading: false,
        error: null,
      } as ReturnType<typeof useGetThemes>);

      vi.mocked(useGetTheme).mockReturnValue({
        data: mockThemeDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetTheme>);

      renderComponent();

      expect(mockOnThemeSelect).toHaveBeenCalledWith('theme-1', mockThemeDetails.theme);
    });

    it('should show empty state when no themes are configured', () => {
      vi.mocked(useGetThemes).mockReturnValue({
        data: {themes: []},
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetThemes>);

      renderComponent();

      expect(screen.getByText('No themes configured')).toBeInTheDocument();
      expect(screen.getByText('You can configure themes later from the Design settings.')).toBeInTheDocument();
    });

    it('should select a different theme when clicking its card', async () => {
      const user = userEvent.setup();
      const mockOnThemeSelectLocal = vi.fn();

      vi.mocked(useGetThemes).mockReturnValue({
        data: {themes: mockThemesList},
        isLoading: false,
        error: null,
      } as ReturnType<typeof useGetThemes>);

      vi.mocked(useGetTheme).mockReturnValue({
        data: mockThemeDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetTheme>);

      renderComponent({onThemeSelect: mockOnThemeSelectLocal});

      const secondThemeCard = screen.getByTestId('theme-card-theme-2');
      await user.click(secondThemeCard);

      expect(mockOnThemeSelectLocal).toHaveBeenCalledWith('theme-1', mockThemeDetails.theme);
    });
  });

  describe('Layout selection', () => {
    const mockLayoutDetails = {
      id: 'layout-1',
      displayName: 'Split screen',
      layout: {screens: {}},
    };

    const mockLayoutsList = [
      {id: 'layout-1', displayName: 'Split screen'},
      {id: 'layout-2', displayName: 'Centered Card'},
    ];

    it('should call onLayoutSelect with layout details when layout is loaded, even though the picker UI is hidden', () => {
      vi.mocked(useGetLayouts).mockReturnValue({
        data: {layouts: mockLayoutsList},
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayouts>);

      vi.mocked(useGetLayout).mockReturnValue({
        data: mockLayoutDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayout>);

      renderComponent();

      expect(mockOnLayoutSelect).toHaveBeenCalledWith('layout-1', mockLayoutDetails.layout);
    });

    it('renders a layout card for each layout when more than one is available', () => {
      vi.mocked(useGetLayouts).mockReturnValue({
        data: {layouts: mockLayoutsList},
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayouts>);

      vi.mocked(useGetLayout).mockReturnValue({
        data: mockLayoutDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayout>);

      renderComponent();

      expect(screen.getByText('Layout')).toBeInTheDocument();
      expect(screen.getByTestId('layout-card-layout-1')).toBeInTheDocument();
      expect(screen.getByTestId('layout-card-layout-2')).toBeInTheDocument();
    });

    it('does not render the layout section when only one layout is available', () => {
      vi.mocked(useGetLayouts).mockReturnValue({
        data: {layouts: [mockLayoutsList[0]]},
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayouts>);

      vi.mocked(useGetLayout).mockReturnValue({
        data: mockLayoutDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayout>);

      renderComponent();

      expect(screen.queryByText('Layout')).not.toBeInTheDocument();
      expect(screen.queryByTestId('layout-card-layout-1')).not.toBeInTheDocument();
    });

    it('does not render the layout section when no layouts are configured', () => {
      vi.mocked(useGetLayouts).mockReturnValue({
        data: {layouts: []},
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayouts>);

      renderComponent();

      expect(screen.queryByText('Layout')).not.toBeInTheDocument();
    });

    it('selects a different layout when clicking its card', async () => {
      const user = userEvent.setup();
      const mockOnLayoutSelectLocal = vi.fn();

      vi.mocked(useGetLayouts).mockReturnValue({
        data: {layouts: mockLayoutsList},
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayouts>);

      vi.mocked(useGetLayout).mockReturnValue({
        data: mockLayoutDetails,
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetLayout>);

      renderComponent({onLayoutSelect: mockOnLayoutSelectLocal});

      const secondLayoutCard = screen.getByTestId('layout-card-layout-2');
      await user.click(secondLayoutCard);

      expect(mockOnLayoutSelectLocal).toHaveBeenCalledWith('layout-1', mockLayoutDetails.layout);
    });
  });

  it("lists the selected project's themes and layouts", () => {
    render(
      <ProjectScopeProvider project={{id: 'project-1'}}>
        <ConfigureDesign {...defaultProps} />
      </ProjectScopeProvider>,
    );

    expect(vi.mocked(useGetLayouts)).toHaveBeenCalledWith({limit: 100, projectId: 'project-1'});
    expect(vi.mocked(useGetThemes)).toHaveBeenCalledWith({limit: 100, projectId: 'project-1'});
  });
});
