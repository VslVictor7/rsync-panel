import tseslint from 'typescript-eslint'
import noEffect from 'eslint-plugin-react-you-might-not-need-an-effect'

export default [
  { ignores: ['dist/**', 'src/generated/**'] },
  ...tseslint.configs.recommended,
  noEffect.configs.recommended,
]
