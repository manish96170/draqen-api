import { CfnOutput, Stack, StackProps } from 'aws-cdk-lib';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { KmsKeys } from '../constructs/kms-keys';
import { Storage } from '../constructs/storage';
import { standardTags } from '../shared/tags';

export interface StorageStackProps extends StackProps {
  readonly config: DraqenConfig;
  readonly keys: KmsKeys;
}

// F27-I07: the five buckets of section 6.3. The env var names (S3_FILES_BUCKET, ...) are wired by the function construct (F27-I09).
export class StorageStack extends Stack {
  public readonly storage: Storage;

  constructor(scope: Construct, id: string, props: StorageStackProps) {
    const { config, keys, ...stackProps } = props;
    super(scope, id, stackProps);
    this.storage = new Storage(this, 'Storage', { config, keys, tags: standardTags(config) });
    for (const [name, b] of Object.entries({ Files: this.storage.files, Exports: this.storage.exports, Mail: this.storage.mail, Audit: this.storage.audit, Site: this.storage.site })) {
      new CfnOutput(this, `${name}BucketName`, { value: b.bucketName });
    }
  }
}
