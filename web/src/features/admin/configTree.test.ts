import { expect, it } from 'vitest'
import { dumpYamlTree, parseYamlTree } from './configTree'

it('preserves ambiguous config strings with double quotes when saving YAML', () => {
  const tree = { enabled: true, code: '001', nested: { value: 'false' } }
  const yaml = dumpYamlTree(tree)
  expect(yaml).toContain('code: "001"')
  expect(yaml).toContain('value: "false"')
  expect(parseYamlTree(yaml)).toEqual(tree)
})
