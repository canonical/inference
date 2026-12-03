package providers

import (
	"sort"

	"github.com/canonical/inference/internal/storage"
)

func mergeSnapProviders(catalog, connected []Provider, stored map[string]storage.Provider) []Provider {
	catalogBySnapName := make(map[string]Provider, len(catalog))
	for _, provider := range catalog {
		catalogBySnapName[provider.SnapInstanceName] = provider
	}

	byInstanceName := make(map[string]Provider, len(stored)+len(connected))
	storedNames := make([]string, 0, len(stored))
	for name := range stored {
		storedNames = append(storedNames, name)
	}
	sort.Strings(storedNames)
	for _, name := range storedNames {
		instanceName := stored[name].SnapInstanceName
		if instanceName == nil {
			continue
		}
		if _, exists := byInstanceName[*instanceName]; exists {
			continue
		}
		byInstanceName[*instanceName] = Provider{
			Name:             name,
			SnapInstanceName: *instanceName,
			Backend:          BackendSnap,
			State:            StateUnknown,
			Connection:       ConnectionNotConnected,
		}
	}
	for _, provider := range connected {
		byInstanceName[provider.SnapInstanceName] = provider
	}

	installedSnapNames := make(map[string]struct{}, len(byInstanceName))
	usedNames := make(map[string]struct{}, len(byInstanceName))
	result := make([]Provider, 0, len(catalog)+len(byInstanceName))
	for instanceName, provider := range byInstanceName {
		snapName := storage.SnapName(instanceName)
		installedSnapNames[snapName] = struct{}{}
		usedNames[provider.Name] = struct{}{}
		if entry, ok := catalogBySnapName[snapName]; ok {
			provider.Engines = entry.Engines
		}
		result = append(result, provider)
	}
	for _, provider := range catalog {
		_, installed := installedSnapNames[provider.SnapInstanceName]
		_, nameUsed := usedNames[provider.Name]
		if !installed && !nameUsed {
			result = append(result, provider)
		}
	}
	return result
}
