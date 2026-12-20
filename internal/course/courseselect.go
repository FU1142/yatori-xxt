package course

import "strings"

type Course struct {
	Key  string
	Name string
}

type Selection struct {
	Keys  map[string]struct{}
	Names map[string]string
}

func NewSelection(courses []Course, includeCourses []string, excludeCourses []string) Selection {
	selection := Selection{
		Keys:  map[string]struct{}{},
		Names: map[string]string{},
	}
	for _, course := range courses {
		if !Allowed(course, includeCourses, excludeCourses) {
			continue
		}
		key := Normalize(course.Key)
		if key == "" {
			continue
		}
		selection.Keys[key] = struct{}{}
		selection.Names[key] = course.Name
	}
	return selection
}

func Allowed(course Course, includeCourses []string, excludeCourses []string) bool {
	includeSet := TextSet(includeCourses)
	excludeSet := TextSet(excludeCourses)

	if len(includeSet) > 0 && !Contains(includeSet, course.Key) && !Contains(includeSet, course.Name) {
		return false
	}
	if Contains(excludeSet, course.Key) || Contains(excludeSet, course.Name) {
		return false
	}
	return true
}

func TextSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		normalized := Normalize(value)
		if normalized == "" {
			continue
		}
		result[normalized] = struct{}{}
	}
	return result
}

func Contains(set map[string]struct{}, value string) bool {
	_, ok := set[Normalize(value)]
	return ok
}

func Normalize(value string) string {
	return strings.TrimSpace(strings.ToLower(value))
}
