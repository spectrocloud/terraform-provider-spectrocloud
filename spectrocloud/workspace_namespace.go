package spectrocloud

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/constants"
)

// Helper function to create V1WorkspaceResourceAllocation from resource allocation map
func toWorkspaceResourceAllocation(resourceAllocation map[string]interface{}) (*models.V1WorkspaceResourceAllocation, error) {
	cpuCoresVal, ok := resourceAllocation["cpu_cores"]
	if !ok || cpuCoresVal == nil {
		return nil, fmt.Errorf("cpu_cores is required in resource_allocation")
	}
	cpuCoresStr, ok := cpuCoresVal.(string)
	if !ok || cpuCoresStr == "" {
		return nil, fmt.Errorf("cpu_cores must be a non-empty string")
	}
	cpu_cores, err := strconv.ParseFloat(resourceAllocation["cpu_cores"].(string), 64)
	if err != nil {
		return nil, err
	}

	// FIX: Safe type assertion for memory_MiB - prevents panic when nil or missing
	memoryVal, ok := resourceAllocation["memory_MiB"]
	if !ok || memoryVal == nil {
		return nil, fmt.Errorf("memory_MiB is required in resource_allocation")
	}
	memoryStr, ok := memoryVal.(string)
	if !ok || memoryStr == "" {
		return nil, fmt.Errorf("memory_MiB must be a non-empty string")
	}
	memory_MiB, err := strconv.ParseFloat(resourceAllocation["memory_MiB"].(string), 64)
	if err != nil {
		return nil, err
	}

	resource_alloc := &models.V1WorkspaceResourceAllocation{
		CPUCores:  cpu_cores,
		MemoryMiB: memory_MiB,
	}

	// Handle GPU configuration if specified - same pattern as cpu_cores and memory_MiB
	if gpuVal, exists := resourceAllocation["gpu"]; exists && gpuVal != nil {
		gpuInt, err := strconv.Atoi(gpuVal.(string))
		if err != nil {
			return nil, fmt.Errorf("invalid gpu value: %v", gpuVal)
		}

		if gpuInt > 0 {
			if gpuInt > constants.Int32MaxValue {
				return nil, fmt.Errorf("gpu value %d is out of range for int32", gpuInt)
			}
			provider := "nvidia" // Default provider for cluster allocations
			// gpu_provider is optional - mainly used for default resource allocations
			if gpuProvider, providerExists := resourceAllocation["gpu_provider"]; providerExists && gpuProvider != nil {
				if providerStr, ok := gpuProvider.(string); ok && providerStr != "" {
					provider = providerStr
				}
			}
			resource_alloc.GpuConfig = &models.V1GpuConfig{
				Limit:    SafeInt32(gpuInt),
				Provider: &provider,
			}
		}
	}

	return resource_alloc, nil
}

func IsRegex(name string) bool {
	if name == "" {
		return false
	}
	last := string(name[len(name)-1])

	if !((strings.HasPrefix(name, "~/") || strings.HasPrefix(name, "/")) && last == "/") {
		return false // not a regular expression since it doesn't start with ~/ / or end with /
	}

	exp := name
	if strings.HasPrefix(name, "~/") && len(name) > 3 {
		exp = name[2 : len(name)-2]
	}
	if strings.HasPrefix(name, "/") && len(name) > 2 {
		exp = name[1 : len(name)-1]
	}

	_, err := regexp.Compile(exp)
	if err == nil {
		return true
	} else {
		return false // not a valid regex doesn't compile
	}
}

// Helper function to flatten V1WorkspaceResourceAllocation to resource allocation map
// includeProvider controls whether to include gpu_provider field (true for default allocations, false for cluster allocations)
func flattenWorkspaceResourceAllocation(resourceAlloc *models.V1WorkspaceResourceAllocation, includeProvider bool) map[string]interface{} {
	result := make(map[string]interface{})

	// Convert CPU cores with bounds checking to prevent integer overflow
	cpuCoresRounded := math.Round(resourceAlloc.CPUCores)
	if cpuCoresRounded > math.MaxInt || cpuCoresRounded < math.MinInt {
		// Fallback to string representation if out of int range
		result["cpu_cores"] = fmt.Sprintf("%.0f", cpuCoresRounded)
	} else {
		result["cpu_cores"] = strconv.Itoa(int(cpuCoresRounded))
	}

	// Convert memory with bounds checking to prevent integer overflow
	memoryMiBRounded := math.Round(resourceAlloc.MemoryMiB)
	if memoryMiBRounded > math.MaxInt || memoryMiBRounded < math.MinInt {
		// Fallback to string representation if out of int range
		result["memory_MiB"] = fmt.Sprintf("%.0f", memoryMiBRounded)
	} else {
		result["memory_MiB"] = strconv.Itoa(int(memoryMiBRounded))
	}

	// Handle GPU configuration if present
	if resourceAlloc.GpuConfig != nil {
		// Convert GPU limit with bounds checking to prevent integer overflow
		gpuLimit := int64(resourceAlloc.GpuConfig.Limit)
		if gpuLimit > math.MaxInt || gpuLimit < math.MinInt {
			// Fallback to string representation if out of int range
			result["gpu"] = fmt.Sprintf("%d", gpuLimit)
		} else {
			result["gpu"] = strconv.Itoa(int(gpuLimit))
		}
		// Only include gpu_provider for default resource allocations, not cluster-specific ones
		if includeProvider {
			if resourceAlloc.GpuConfig.Provider != nil {
				result["gpu_provider"] = *resourceAlloc.GpuConfig.Provider
			} else {
				result["gpu_provider"] = "nvidia" // Default provider
			}
		}
	} else {
		result["gpu"] = "0"
		if includeProvider {
			result["gpu_provider"] = ""
		}
	}

	return result
}
