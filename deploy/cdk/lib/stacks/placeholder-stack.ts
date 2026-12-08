import { Annotations, Stack, StackProps } from 'aws-cdk-lib';
import { Construct } from 'constructs';

// No resources yet (F27-I01 scaffold). Later units add constructs to the stacks named in lib/shared/naming.ts.
export class PlaceholderStack extends Stack {
  constructor(scope: Construct, id: string, props?: StackProps) {
    super(scope, id, props);
    Annotations.of(this).acknowledgeWarning('CloudFormation-Validate::F0001', 'scaffold stack, resources come in later units');
  }
}
