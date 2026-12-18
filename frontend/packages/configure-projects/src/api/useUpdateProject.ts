// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import ProjectQueryKeys from '../constants/project-query-keys';
import type {Project, ProjectListResponse} from '../models/project';
import type {UpdateProjectRequest} from '../models/requests';

/** The project to update and what it becomes. */
export interface UpdateProjectVariables {
  id: string;
  data: UpdateProjectRequest;
}

/** Updates a project, then refreshes the project list the header and the navigation read. */
export default function useUpdateProject(): UseMutationResult<Project, Error, UpdateProjectVariables> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient = useQueryClient();
  const {t} = useTranslation();
  const {showToast} = useToast();

  return useMutation<Project, Error, UpdateProjectVariables>({
    mutationFn: async ({id, data}: UpdateProjectVariables): Promise<Project> => {
      const response: {data: Project} = await http.request({
        url: `${getServerUrl()}/projects/${encodeURIComponent(id)}`,
        method: 'PUT',
        headers: {'Content-Type': 'application/json'},
        data,
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
    onSuccess: (project) => {
      // The navigation follows the project's managed types, so it changes before the refetch lands.
      queryClient.setQueryData<ProjectListResponse>([ProjectQueryKeys.PROJECTS], (current) =>
        current
          ? {...current, projects: current.projects.map((item) => (item.id === project.id ? project : item))}
          : current,
      );
      queryClient.invalidateQueries({queryKey: [ProjectQueryKeys.PROJECTS]}).catch(() => {
        // Ignore invalidation errors
      });
      showToast(t('projects:update.success', 'Project updated'), 'success');
    },
  });
}
