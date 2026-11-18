// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package component

import (
	"fmt"
	"strings"

	apiextschema "k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/validation/schemautil"
)

// ValidateAgentTypeSpec validates an AgentType spec at admission: its schemas, the
// expressions of its templates and rules against the context of an agent, its readyWhen
// expressions, the resources its workloadType allows, and its trait and workflow
// references. A ClusterAgentType is validated in its namespace-scoped form.
//
// It checks only the object itself. Whether a referenced trait or workflow exists is
// checked by the Agent controller.
func ValidateAgentTypeSpec(spec *v1alpha1.AgentTypeSpec, basePath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	parametersSchema, envConfigsSchema, schemaErrs := schemautil.ExtractAndValidateSchemas(
		spec.Parameters, spec.EnvironmentConfigs, basePath,
	)
	allErrs = append(allErrs, schemaErrs...)

	allErrs = append(allErrs, ValidateAgentTypeResourcesWithSchema(spec, parametersSchema, envConfigsSchema, basePath)...)
	allErrs = append(allErrs, ValidateAgentWorkloadResources(spec.WorkloadType, spec.Resources, basePath.Child("resources"))...)
	allErrs = append(allErrs, validateAgentTypeTraits(spec, basePath)...)
	allErrs = append(allErrs, validateAgentTypeWorkflows(spec, basePath)...)
	allErrs = append(allErrs, ValidateAllowedEndpoints(spec.AllowedEndpoints, basePath.Child("allowedEndpoints"))...)

	return allErrs
}

// ValidateAgentTypeResourcesWithSchema type-checks the expressions of an AgentType:
// its templates, includeWhen, forEach and rules against the context of an agent, and
// each readyWhen as a boolean against the context that readyWhen reads.
func ValidateAgentTypeResourcesWithSchema(
	spec *v1alpha1.AgentTypeSpec,
	parametersSchema *apiextschema.Structural,
	environmentConfigsSchema *apiextschema.Structural,
	basePath *field.Path,
) field.ErrorList {
	opts := SchemaOptions{
		ParametersSchema:         parametersSchema,
		EnvironmentConfigsSchema: environmentConfigsSchema,
	}
	validator, err := NewCELValidator(AgentTypeResource, opts)
	if err != nil {
		return field.ErrorList{field.InternalError(basePath, fmt.Errorf("failed to create CEL validator: %w", err))}
	}

	resources := make([]v1alpha1.ResourceTemplate, len(spec.Resources))
	for i := range spec.Resources {
		resources[i] = spec.Resources[i].ToResourceTemplate()
	}
	allErrs := validateResourcesWithValidator(validator, resources, nil,
		spec.PreRenderValidations, spec.PostRenderValidations, basePath)

	readyWhenValidator, err := NewCELValidator(ReadyWhenResource, opts)
	if err != nil {
		return append(allErrs, field.InternalError(basePath, fmt.Errorf("failed to create readyWhen validator: %w", err)))
	}
	for i := range spec.Resources {
		if spec.Resources[i].ReadyWhen == "" {
			continue
		}
		path := basePath.Child("resources").Index(i).Child("readyWhen")
		allErrs = append(allErrs, validateReadyWhen(spec.Resources[i].ReadyWhen, readyWhenValidator, path)...)
	}
	return allErrs
}

// validateReadyWhen checks that a readyWhen expression is a boolean that reads only
// what readyWhen may read.
func validateReadyWhen(readyWhen string, validator *CELValidator, path *field.Path) field.ErrorList {
	expr, ok := extractCELFromTemplate(readyWhen)
	if !ok {
		return field.ErrorList{field.Invalid(path, readyWhen, "readyWhen must be wrapped in ${...}")}
	}
	if err := validator.ValidateBooleanExpression(expr, validator.GetBaseEnv()); err != nil {
		return field.ErrorList{field.Invalid(path, readyWhen,
			fmt.Sprintf("readyWhen must return a boolean and may read only applied, metadata, parameters, environmentConfigs and dataplane: %v", err))}
	}
	return nil
}

// ValidateAgentWorkloadResources checks the resources that the workloadType of an
// AgentType allows. A deployment type renders exactly one Deployment, whose id is
// deployment, and none of the other Kubernetes workload kinds. An agent-sandbox or
// agent-substrate type renders none of the Kubernetes workload kinds, as its runtime
// runs the agent, and it needs at least one readyWhen.
func ValidateAgentWorkloadResources(workloadType string, resources []v1alpha1.AgentResourceTemplate, basePath *field.Path) field.ErrorList {
	if workloadType == v1alpha1.AgentWorkloadTypeDeployment {
		templates := make([]v1alpha1.ResourceTemplate, len(resources))
		for i := range resources {
			templates[i] = resources[i].ToResourceTemplate()
		}
		allErrs := ValidateWorkloadResources(workloadType, templates, basePath)
		for i := range resources {
			if resources[i].ID != v1alpha1.AgentWorkloadTypeDeployment {
				continue
			}
			if kind := templateKind(resources[i]); kind != "" && !strings.EqualFold(kind, "Deployment") {
				allErrs = append(allErrs, field.Invalid(basePath.Index(i).Child("template", "kind"), kind,
					"the resource with the id deployment must be the Deployment of the agent"))
			}
		}
		return allErrs
	}

	allErrs := field.ErrorList{}
	hasReadyWhen := false
	for i := range resources {
		templatePath := basePath.Index(i).Child("template")
		if resources[i].ReadyWhen != "" {
			hasReadyWhen = true
		}
		if resources[i].Template == nil {
			allErrs = append(allErrs, field.Required(templatePath, "template is required"))
			continue
		}
		obj, errs := ValidateResourceTemplateStructure(*resources[i].Template, templatePath)
		allErrs = append(allErrs, errs...)
		if obj == nil {
			continue
		}
		if gv, err := schema.ParseGroupVersion(obj.APIVersion); err == nil && IsBuiltInWorkloadGVK(gv.Group, obj.Kind) {
			allErrs = append(allErrs, field.Forbidden(templatePath.Child("kind"),
				fmt.Sprintf("an AgentType of workloadType %s must not render a Kubernetes workload (kind %q); its runtime runs the agent",
					workloadType, obj.Kind)))
		}
	}
	if !hasReadyWhen {
		allErrs = append(allErrs, field.Required(basePath,
			fmt.Sprintf("an AgentType of workloadType %s needs at least one resource with readyWhen, as OpenChoreo has no health check for the objects of its runtime",
				workloadType)))
	}
	return allErrs
}

// templateKind returns the literal kind of a resource template, or "" when it cannot
// be read. ValidateResourceTemplateStructure reports why.
func templateKind(r v1alpha1.AgentResourceTemplate) string {
	if r.Template == nil {
		return ""
	}
	obj, _ := ValidateResourceTemplateStructure(*r.Template, field.NewPath("template"))
	if obj == nil {
		return ""
	}
	return obj.Kind
}

// validateAgentTypeTraits checks the embedded traits (a name and an instance name,
// unique among them) and the allowed traits (no duplicates, and none that is also
// embedded).
func validateAgentTypeTraits(spec *v1alpha1.AgentTypeSpec, basePath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	traitsPath := basePath.Child("traits")

	instanceNames := map[string]int{}
	embedded := map[string]bool{}
	for i, t := range spec.Traits {
		path := traitsPath.Index(i)
		if t.Name == "" {
			allErrs = append(allErrs, field.Required(path.Child("name"), "trait name is required"))
		}
		if t.InstanceName == "" {
			allErrs = append(allErrs, field.Required(path.Child("instanceName"), "trait instanceName is required"))
		}
		if prev, exists := instanceNames[t.InstanceName]; exists {
			allErrs = append(allErrs, field.Duplicate(path.Child("instanceName"),
				fmt.Sprintf("instanceName %q is already used by trait at index %d", t.InstanceName, prev)))
		}
		instanceNames[t.InstanceName] = i
		embedded[traitKey(string(t.Kind), t.Name)] = true
	}

	allowedPath := basePath.Child("allowedTraits")
	seen := map[string]bool{}
	for i, ref := range spec.AllowedTraits {
		path := allowedPath.Index(i)
		if ref.Name == "" {
			allErrs = append(allErrs, field.Required(path.Child("name"), "allowed trait name must not be empty"))
			continue
		}
		key := traitKey(string(ref.Kind), ref.Name)
		if seen[key] {
			allErrs = append(allErrs, field.Duplicate(path, key))
		}
		seen[key] = true
		if embedded[key] {
			allErrs = append(allErrs, field.Invalid(path, ref.Name,
				"trait is already embedded in spec.traits and cannot also be in allowedTraits"))
		}
	}
	return allErrs
}

// traitKey identifies a trait by kind and name. An empty kind is a Trait.
func traitKey(kind, name string) string {
	if kind == "" {
		kind = string(v1alpha1.TraitRefKindTrait)
	}
	return kind + ":" + name
}

// validateAgentTypeWorkflows checks that the allowed workflows have names and no
// duplicates.
func validateAgentTypeWorkflows(spec *v1alpha1.AgentTypeSpec, basePath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	allowedPath := basePath.Child("allowedWorkflows")
	seen := map[string]bool{}
	for i, ref := range spec.AllowedWorkflows {
		path := allowedPath.Index(i)
		if ref.Name == "" {
			allErrs = append(allErrs, field.Required(path.Child("name"), "allowed workflow name must not be empty"))
			continue
		}
		key := string(ref.Kind) + ":" + ref.Name
		if seen[key] {
			allErrs = append(allErrs, field.Duplicate(path, key))
		}
		seen[key] = true
	}
	return allErrs
}
